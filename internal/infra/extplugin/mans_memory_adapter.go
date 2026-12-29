package extplugin

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
)

const (
	defaultMutationTimeout = 2 * time.Second
	defaultInitTimeout     = 5 * time.Second
)

// MansMemoryConfig configures the optional mans.ukar.memory v1.0 client.
// Precedence: MCPCmd (persistent stdio), UnixSocket (AF_UNIX HTTP), HTTPURL (loopback Plane 2).
type MansMemoryConfig struct {
	MCPCmd        string
	UnixSocket    string
	HTTPURL       string
	AuthToken     string
	AuthTokenFile string
	RecallTimeout time.Duration
	InitTimeout   time.Duration
}

// MansMemoryAdapter implements domain.EpisodicMemoryPort over MCP 2025-03-26.
type MansMemoryAdapter struct {
	cfg         MansMemoryConfig
	bearerToken string
	httpClient  *http.Client
	seq         atomic.Int64

	mu        sync.Mutex
	sessionID string
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	reader    *bufio.Reader
}

// NewMansMemoryAdapter constructs an optional mans.ukar.memory v1.0 adapter.
func NewMansMemoryAdapter(cfg MansMemoryConfig) *MansMemoryAdapter {
	if cfg.RecallTimeout <= 0 {
		cfg.RecallTimeout = domain.DefaultEpisodicRecallTimeoutMS * time.Millisecond
	}
	if cfg.InitTimeout <= 0 {
		cfg.InitTimeout = defaultInitTimeout
	}
	client := &http.Client{Timeout: defaultMutationTimeout}
	if sock := strings.TrimSpace(cfg.UnixSocket); sock != "" {
		client = newUnixHTTPClient(sock, defaultMutationTimeout)
	}
	return &MansMemoryAdapter{
		cfg:         cfg,
		bearerToken: resolveBearerTokenValue(cfg.AuthToken, cfg.AuthTokenFile),
		httpClient:  client,
	}
}

// EpisodeRecall executes op="episode_recall" with a strict sync fail-open timeout.
func (a *MansMemoryAdapter) EpisodeRecall(ctx context.Context, req domain.EpisodeRecallRequest) (domain.EpisodeRecallResponse, error) {
	if err := domain.ValidateRecallRequest(req); err != nil {
		return domain.EpisodeRecallResponse{}, err
	}
	args := map[string]any{
		"contract_id":      domain.EpisodicMemoryContractID,
		"contract_version": domain.EpisodicMemoryContractVersion,
		"correlation_id":   req.CorrelationID,
		"actor":            domain.EpisodicMemoryActor,
		"op":               "episode_recall",
	}
	setOptStr(args, "workspace", req.Workspace)
	if len(req.Consult) > 0 {
		args["consult"] = req.Consult
	}
	setOptStr(args, "epistemic_grade", req.EpistemicGrade)
	if req.Provenance != nil {
		args["provenance"] = req.Provenance
	}
	setOptStr(args, "topic", req.Topic)
	setOptStr(args, "sprint_id", req.SprintID)
	setOptStr(args, "card_id", req.CardID)
	setOptStr(args, "query", req.Query)
	if req.MaxHits > 0 {
		args["max_hits"] = req.MaxHits
	}
	if req.MaxBytes > 0 {
		args["max_bytes"] = req.MaxBytes
	}
	if req.IncludeAntigens {
		args["include_antigens"] = true
	}
	if req.IncludeResident {
		args["include_resident"] = true
	}

	callCtx, cancel := context.WithTimeout(ctx, a.cfg.RecallTimeout)
	defer cancel()
	raw, err := a.callPartnerContract(callCtx, args)
	if err != nil {
		return domain.EpisodeRecallResponse{}, err
	}
	var out domain.EpisodeRecallResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return domain.EpisodeRecallResponse{}, fmt.Errorf("decode episode_recall response: %w", err)
	}
	if !out.OK {
		return out, contractErr(out.Error, out.Code)
	}
	return out, nil
}

// SegmentRecord executes op="segment_record".
func (a *MansMemoryAdapter) SegmentRecord(ctx context.Context, req domain.SegmentRecordRequest) (domain.EpisodicMutationResponse, error) {
	if err := domain.ValidateSegmentRecordRequest(req); err != nil {
		return domain.EpisodicMutationResponse{}, err
	}
	args := map[string]any{
		"contract_id":      domain.EpisodicMemoryContractID,
		"contract_version": domain.EpisodicMemoryContractVersion,
		"correlation_id":   req.CorrelationID,
		"idempotency_key":  req.IdempotencyKey,
		"actor":            domain.EpisodicMemoryActor,
		"op":               "segment_record",
	}
	setOptStr(args, "workspace", req.Workspace)
	setOptStr(args, "epistemic_grade", req.EpistemicGrade)
	if req.Provenance != nil {
		args["provenance"] = req.Provenance
	}
	setOptStr(args, "topic", req.Topic)
	setOptStr(args, "sprint_id", req.SprintID)
	setOptStr(args, "card_id", req.CardID)
	setOptStr(args, "kind", req.Kind)
	setOptStr(args, "outcome", req.Outcome)
	setOptStr(args, "note", req.Note)
	setOptStr(args, "problem", req.Problem)
	setOptStr(args, "failed_attempt", req.FailedAttempt)
	setOptStr(args, "working_solution", req.WorkingSolution)
	setOptStr(args, "lesson", req.Lesson)
	setOptStr(args, "antigen_id", req.AntigenID)
	if req.DurationSec > 0 {
		args["duration_sec"] = req.DurationSec
	}
	return a.callMutation(ctx, "segment_record", args)
}

// EpisodeConsolidate executes op="episode_consolidate".
func (a *MansMemoryAdapter) EpisodeConsolidate(ctx context.Context, req domain.EpisodeConsolidateRequest) (domain.EpisodicMutationResponse, error) {
	if err := domain.ValidateConsolidateRequest(req); err != nil {
		return domain.EpisodicMutationResponse{}, err
	}
	args := map[string]any{
		"contract_id":      domain.EpisodicMemoryContractID,
		"contract_version": domain.EpisodicMemoryContractVersion,
		"correlation_id":   req.CorrelationID,
		"idempotency_key":  req.IdempotencyKey,
		"actor":            domain.EpisodicMemoryActor,
		"op":               "episode_consolidate",
		"outcome":          req.Outcome,
	}
	if req.EpisodeID > 0 {
		args["episode_id"] = req.EpisodeID
	}
	setOptStr(args, "workspace", req.Workspace)
	setOptStr(args, "epistemic_grade", req.EpistemicGrade)
	if req.Provenance != nil {
		args["provenance"] = req.Provenance
	}
	setOptStr(args, "topic", req.Topic)
	setOptStr(args, "recipe", req.Recipe)
	if req.RunSleep {
		args["run_sleep"] = true
	}
	if req.MaxResidentBytes > 0 {
		args["max_resident_bytes"] = req.MaxResidentBytes
	}
	return a.callMutation(ctx, "episode_consolidate", args)
}

// AntigenResolve executes op="antigen_resolve".
func (a *MansMemoryAdapter) AntigenResolve(ctx context.Context, req domain.AntigenResolveRequest) (domain.EpisodicMutationResponse, error) {
	if err := domain.ValidateAntigenResolveRequest(req); err != nil {
		return domain.EpisodicMutationResponse{}, err
	}
	args := map[string]any{
		"contract_id":         domain.EpisodicMemoryContractID,
		"contract_version":    domain.EpisodicMemoryContractVersion,
		"correlation_id":      req.CorrelationID,
		"idempotency_key":     req.IdempotencyKey,
		"actor":               domain.EpisodicMemoryActor,
		"op":                  "antigen_resolve",
		"antigen_id":          req.AntigenID,
		"positive_pattern_id": req.PositivePatternID,
		"solution_summary":    req.SolutionSummary,
	}
	setOptStr(args, "workspace", req.Workspace)
	setOptStr(args, "epistemic_grade", req.EpistemicGrade)
	if req.Provenance != nil {
		args["provenance"] = req.Provenance
	}
	setOptStr(args, "specialty", req.Specialty)
	return a.callMutation(ctx, "antigen_resolve", args)
}

func (a *MansMemoryAdapter) callMutation(ctx context.Context, op string, args map[string]any) (domain.EpisodicMutationResponse, error) {
	callCtx, cancel := context.WithTimeout(ctx, defaultMutationTimeout)
	defer cancel()
	raw, err := a.callPartnerContract(callCtx, args)
	if err != nil {
		return domain.EpisodicMutationResponse{}, err
	}
	var out domain.EpisodicMutationResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return domain.EpisodicMutationResponse{}, fmt.Errorf("decode %s response: %w", op, err)
	}
	if !out.OK {
		return out, contractErr(out.Error, out.Code)
	}
	return out, nil
}

// Close terminates any persistent MCP stdio child process cleanly.
// Per MANS Plane 2 contract, DELETE /mcp is never sent over HTTP or AF_UNIX.
func (a *MansMemoryAdapter) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.resetLocked()
	a.sessionID = ""
	return nil
}

func (a *MansMemoryAdapter) resetLocked() {
	if a.stdin != nil {
		_ = a.stdin.Close()
		a.stdin = nil
	}
	if a.cmd != nil {
		_ = a.cmd.Process.Kill()
		_ = a.cmd.Wait()
		a.cmd = nil
	}
	a.reader = nil
}

func (a *MansMemoryAdapter) ensureStdioLocked(ctx context.Context) error {
	if a.cmd != nil && a.stdin != nil && a.reader != nil {
		return nil
	}
	envExtra, bin, args, err := parseCommandSpec(a.cfg.MCPCmd)
	if err != nil {
		return err
	}
	cmd := exec.Command(bin, args...) //nolint:gosec // direct argv, no shell
	cmd.Env = mergedPluginEnv(envExtra)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	a.cmd = cmd
	a.stdin = stdin
	a.reader = bufio.NewReaderSize(stdout, 64*1024)

	initCtx, cancel := context.WithTimeout(ctx, a.cfg.InitTimeout)
	defer cancel()
	initReq := map[string]any{
		"jsonrpc": "2.0",
		"id":      a.seq.Add(1),
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": mcpProtocolVersion,
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "ukar-episodic", "version": "1.0.0"},
		},
	}
	if _, err := a.roundTripStdioLocked(initCtx, initReq); err != nil {
		a.resetLocked()
		return fmt.Errorf("mcp initialize failed: %w", err)
	}
	return nil
}

func (a *MansMemoryAdapter) roundTripStdioLocked(ctx context.Context, payload map[string]any) ([]byte, error) {
	if err := writeJSONLine(a.stdin, payload); err != nil {
		return nil, err
	}
	type readRes struct {
		line []byte
		err  error
	}
	ch := make(chan readRes, 1)
	go func() {
		b, err := readJSONLine(a.reader)
		ch <- readRes{line: b, err: err}
	}()
	select {
	case <-ctx.Done():
		a.resetLocked()
		return nil, ctx.Err()
	case r := <-ch:
		return r.line, r.err
	}
}

func (a *MansMemoryAdapter) callPartnerContract(ctx context.Context, args map[string]any) ([]byte, error) {
	rpcReq := map[string]any{
		"jsonrpc": "2.0",
		"id":      a.seq.Add(1),
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "mans_partner_contract",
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

func (a *MansMemoryAdapter) callStdio(ctx context.Context, rpcReq map[string]any) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.ensureStdioLocked(ctx); err != nil {
		return nil, err
	}
	raw, err := a.roundTripStdioLocked(ctx, rpcReq)
	if err != nil && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		a.resetLocked()
		if err2 := a.ensureStdioLocked(ctx); err2 != nil {
			return nil, err2
		}
		raw, err = a.roundTripStdioLocked(ctx, rpcReq)
	}
	return raw, err
}

func (a *MansMemoryAdapter) callHTTP(ctx context.Context, url string, rpcReq map[string]any) ([]byte, error) {
	body, err := json.Marshal(rpcReq)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if a.bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+a.bearerToken)
	}
	a.mu.Lock()
	sid := a.sessionID
	a.mu.Unlock()
	if sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if respSID := strings.TrimSpace(resp.Header.Get("Mcp-Session-Id")); respSID != "" {
		a.mu.Lock()
		a.sessionID = respSID
		a.mu.Unlock()
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusServiceUnavailable {
		return nil, fmt.Errorf("%w: mcp http status %d", domain.ErrUnavailable, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mcp http status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 256*1024))
}

func extractContractJSON(rawRPC []byte) ([]byte, error) {
	var env struct {
		Result struct {
			StructuredContent json.RawMessage `json:"structuredContent"`
			Content           []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rawRPC, &env); err != nil {
		return nil, fmt.Errorf("decode mcp response: %w", err)
	}
	if env.Error != nil {
		return nil, fmt.Errorf("mcp error: %s", env.Error.Message)
	}
	if len(env.Result.StructuredContent) > 0 && string(env.Result.StructuredContent) != "null" {
		return env.Result.StructuredContent, nil
	}
	if len(env.Result.Content) > 0 {
		return []byte(env.Result.Content[0].Text), nil
	}
	return nil, errors.New("empty mcp tool result")
}

func contractErr(msg string, code int) error {
	if msg == "workspace_confinement_denied" {
		return fmt.Errorf("%w (code=%d)", domain.ErrWorkspaceConfinement, code)
	}
	return fmt.Errorf("episodic memory contract error: %s (code=%d)", msg, code)
}

func setOptStr(m map[string]any, key, val string) {
	if v := strings.TrimSpace(val); v != "" {
		m[key] = v
	}
}
