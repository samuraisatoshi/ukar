package extplugin

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
)

var _ domain.EpisodicMemoryV15Port = (*MansMemoryAdapter)(nil)

// Precheck runs MANS v0.15 mans_precheck with a strict fail-open recall timeout.
// On older Plane 2 daemons lacking mans_precheck, it synthesizes a conservative verdict via EpisodeRecall.
func (a *MansMemoryAdapter) Precheck(ctx context.Context, req domain.PrecheckRequest) (domain.PrecheckResponse, error) {
	if err := domain.ValidatePrecheckRequest(req); err != nil {
		return domain.PrecheckResponse{}, err
	}
	args := map[string]any{}
	setOptStr(args, "workspace", req.Workspace)
	setOptStr(args, "topic", req.Topic)
	setOptStr(args, "action", req.Action)

	callCtx, cancel := context.WithTimeout(ctx, a.cfg.RecallTimeout)
	defer cancel()
	raw, err := a.callNamedTool(callCtx, "mans_precheck", args)
	if err != nil {
		if isUnsupportedToolErr(err) {
			return a.precheckRecallFallback(callCtx, req)
		}
		return domain.PrecheckResponse{}, err
	}
	var out domain.PrecheckResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return domain.PrecheckResponse{}, fmt.Errorf("decode mans_precheck response: %w", err)
	}
	if !out.OK {
		if isUnsupportedToolMsg(out.Error) {
			return a.precheckRecallFallback(callCtx, req)
		}
		return out, fmt.Errorf("mans_precheck error: %s", out.Error)
	}
	if out.Source == "" {
		out.Source = "mans_precheck"
	}
	return out, nil
}

// QuarantineReview executes MANS v0.15 mans_quarantine_review (list|promote|reject).
func (a *MansMemoryAdapter) QuarantineReview(ctx context.Context, req domain.QuarantineReviewRequest) (domain.QuarantineReviewResponse, error) {
	if err := domain.ValidateQuarantineReviewRequest(req); err != nil {
		return domain.QuarantineReviewResponse{}, err
	}
	args := map[string]any{"op": req.Op}
	setOptStr(args, "workspace", req.Workspace)
	if req.ClaimID > 0 {
		args["claim_id"] = req.ClaimID
	}
	callCtx, cancel := context.WithTimeout(ctx, defaultMutationTimeout)
	defer cancel()
	raw, err := a.callNamedTool(callCtx, "mans_quarantine_review", args)
	if err != nil {
		return domain.QuarantineReviewResponse{}, err
	}
	var out domain.QuarantineReviewResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return domain.QuarantineReviewResponse{}, fmt.Errorf("decode mans_quarantine_review response: %w", err)
	}
	if !out.OK {
		return out, fmt.Errorf("mans_quarantine_review error: %s", out.Error)
	}
	return out, nil
}

func (a *MansMemoryAdapter) precheckRecallFallback(ctx context.Context, req domain.PrecheckRequest) (domain.PrecheckResponse, error) {
	rec, err := a.EpisodeRecall(ctx, domain.EpisodeRecallRequest{
		CorrelationID:   fmt.Sprintf("precheck-%d", time.Now().UnixNano()),
		Workspace:       req.Workspace,
		EpistemicGrade:  domain.GradeObservedFact,
		Topic:           req.Topic,
		Query:           req.Action,
		MaxHits:         8,
		MaxBytes:        2048,
		IncludeAntigens: true,
		IncludeResident: false,
	})
	if err != nil {
		return domain.PrecheckResponse{}, err
	}
	var antigens []domain.PrecheckAntigen
	for _, m := range rec.LymphaticMarkers {
		if strings.EqualFold(strings.TrimSpace(m.Status), "resolved") {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(m.Kind), "POSITIVE_PATTERN") {
			continue
		}
		id := strings.TrimSpace(m.AntigenID)
		if id == "" {
			id = strings.TrimSpace(m.ID)
		}
		sum := strings.TrimSpace(m.Summary)
		if sum == "" {
			sum = strings.TrimSpace(m.SolutionSummary)
		}
		antigens = append(antigens, domain.PrecheckAntigen{ID: id, Summary: sum})
	}
	verdict := domain.PrecheckVerdictAllow
	riskBP := 2000
	if len(antigens) > 0 || len(rec.AntiPatterns) > 0 {
		verdict = domain.PrecheckVerdictCaution
		riskBP = 5500
	}
	return domain.PrecheckResponse{
		OK:       true,
		Verdict:  verdict,
		RiskBP:   riskBP,
		Antigens: antigens,
		Source:   "recall_fallback",
	}, nil
}

func (a *MansMemoryAdapter) callNamedTool(ctx context.Context, toolName string, args map[string]any) ([]byte, error) {
	rpcReq := map[string]any{
		"jsonrpc": "2.0",
		"id":      a.seq.Add(1),
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": args,
		},
	}
	var rawRPC []byte
	var err error
	if strings.TrimSpace(a.cfg.MCPCmd) != "" {
		rawRPC, err = a.callStdio(ctx, rpcReq)
	} else if sock := strings.TrimSpace(a.cfg.UnixSocket); sock != "" {
		if _, serr := os.Stat(sock); serr != nil {
			return nil, fmt.Errorf("%w: unix socket unavailable: %v", domain.ErrUnavailable, serr)
		}
		rawRPC, err = a.callHTTP(ctx, "http://127.0.0.1/mcp", rpcReq)
	} else if strings.TrimSpace(a.cfg.HTTPURL) != "" {
		url := strings.TrimRight(strings.TrimSpace(a.cfg.HTTPURL), "/")
		if !strings.HasSuffix(url, "/mcp") {
			url += "/mcp"
		}
		rawRPC, err = a.callHTTP(ctx, url, rpcReq)
	} else {
		return nil, domain.ErrUnavailable
	}
	if err != nil {
		return nil, err
	}
	return extractContractJSON(rawRPC)
}

func isUnsupportedToolErr(err error) bool {
	if err == nil {
		return false
	}
	return isUnsupportedToolMsg(err.Error())
}

func isUnsupportedToolMsg(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "unknown tool") ||
		strings.Contains(m, "method not found") ||
		strings.Contains(m, "not found") ||
		strings.Contains(m, "unsupported") ||
		strings.Contains(m, "disabled") ||
		strings.Contains(m, "plane 2")
}
