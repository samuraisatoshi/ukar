package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	domainext "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
	kbhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// EpisodicBrief summarizes active collective memory for session and worker entry points.
type EpisodicBrief struct {
	Enabled         bool     `json:"enabled"`
	CanonicalTopic  string   `json:"canonical_topic,omitempty"`
	PrecheckVerdict string   `json:"precheck_verdict,omitempty"`
	RiskBP          int      `json:"risk_bp,omitempty"`
	ActiveAntigens  []string `json:"active_antigens,omitempty"`
	ResidentSummary string   `json:"resident_summary,omitempty"`
}

// BuildEpisodicBrief performs a fail-open 150 ms recall/precheck for briefing injection.
func (r *mansRuntime) BuildEpisodicBrief(ctx context.Context, workspaceID, topicHint, query string) EpisodicBrief {
	if r == nil {
		return EpisodicBrief{}
	}
	ws := mansSlug(workspaceID)
	if ws == "" {
		return EpisodicBrief{}
	}
	topic := domainext.CanonicalTopic(topicHint, query)
	callCtx, cancel := context.WithTimeout(ctx, domainext.DefaultEpisodicRecallTimeoutMS*time.Millisecond)
	defer cancel()

	brief := EpisodicBrief{
		Enabled:        true,
		CanonicalTopic: topic,
	}
	if r.v15 != nil {
		if pc, err := r.v15.Precheck(callCtx, domainext.PrecheckRequest{
			Workspace: ws,
			Topic:     topic,
			Action:    mansTrunc(query, 255),
		}); err == nil && pc.OK {
			brief.PrecheckVerdict = pc.Verdict
			brief.RiskBP = pc.RiskBP
			for _, ag := range pc.Antigens {
				brief.ActiveAntigens = append(brief.ActiveAntigens, mansFirstNonEmpty(ag.Summary, ag.ID))
			}
		}
	}
	if rec, err := r.port.EpisodeRecall(callCtx, domainext.EpisodeRecallRequest{
		CorrelationID:   mansID("brief-" + mansShortHash(ws, topic)),
		Workspace:       ws,
		EpistemicGrade:  domainext.GradeObservedFact,
		Topic:           topic,
		Query:           mansTrunc(query, 255),
		MaxHits:         4,
		MaxBytes:        1536,
		IncludeAntigens: true,
		IncludeResident: true,
	}); err == nil && rec.OK {
		brief.ResidentSummary = mansTrunc(rec.ResidentBlock, 280)
		if len(brief.ActiveAntigens) == 0 {
			for _, m := range rec.LymphaticMarkers {
				if strings.EqualFold(m.Status, "resolved") || strings.EqualFold(m.Kind, "POSITIVE_PATTERN") {
					continue
				}
				if s := mansFirstNonEmpty(m.Summary, m.SolutionSummary, m.ID); s != "" {
					brief.ActiveAntigens = append(brief.ActiveAntigens, s)
				}
			}
		}
	}
	return brief
}

// FormatEpisodicBriefMarkdown renders a compact worker prompt overlay when high-signal data exists.
func FormatEpisodicBriefMarkdown(b EpisodicBrief, idPrefix string) string {
	if !b.Enabled {
		return ""
	}
	hasSignal := len(b.ActiveAntigens) > 0 || b.ResidentSummary != "" ||
		b.PrecheckVerdict == domainext.PrecheckVerdictCaution || b.PrecheckVerdict == domainext.PrecheckVerdictBlock
	if !hasSignal {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("## Collective Episodic Memory\n")
	if b.CanonicalTopic != "" {
		fmt.Fprintf(&sb, "- Topic: `%s`\n", b.CanonicalTopic)
	}
	if b.PrecheckVerdict != "" {
		fmt.Fprintf(&sb, "- Precheck: **%s** (risk_bp=%d)\n", b.PrecheckVerdict, b.RiskBP)
	}
	for i, ag := range b.ActiveAntigens {
		if i >= 4 {
			break
		}
		fmt.Fprintf(&sb, "- Active antigen: %s\n", ag)
	}
	if b.ResidentSummary != "" {
		fmt.Fprintf(&sb, "- Resident lesson: %s\n", b.ResidentSummary)
	}
	if idPrefix != "" {
		fmt.Fprintf(&sb, "- Idempotency prefix: `%s-<op>-<seq>`\n", idPrefix)
	}
	return sb.String()
}

type episodicBriefLinesProvider struct {
	rt *mansRuntime
}

func (p episodicBriefLinesProvider) BriefLines(ctx context.Context, workspaceID, target string, maxLines int) []string {
	if p.rt == nil || maxLines <= 0 {
		return nil
	}
	b := p.rt.BuildEpisodicBrief(ctx, workspaceID, target, target)
	var out []string
	for _, ag := range b.ActiveAntigens {
		out = append(out, "antigen: "+ag)
		if len(out) >= maxLines {
			return out
		}
	}
	if b.ResidentSummary != "" && len(out) < maxLines {
		out = append(out, "resident: "+b.ResidentSummary)
	}
	return out
}

func registerMansEndpoints(deps coreDeps, mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/episodic.precheck", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			WorkspaceID string `json:"workspace_id"`
			Topic       string `json:"topic"`
			Action      string `json:"action"`
		}
		if !httputil.DecodeJSON(w, r, &req) {
			return
		}
		ws := strings.TrimSpace(req.WorkspaceID)
		if ws == "" {
			ws = strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
		}
		if ws == "" {
			ws = deps.workspaceID
		}
		if deps.mans == nil || deps.mans.v15 == nil {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"enabled": false,
				"ok":      true,
				"verdict": domainext.PrecheckVerdictAllow,
				"risk_bp": 0,
				"source":  "disabled",
			})
			return
		}
		topic := domainext.CanonicalTopic(req.Topic, req.Action)
		res, err := deps.mans.v15.Precheck(r.Context(), domainext.PrecheckRequest{
			Workspace: mansSlug(ws),
			Topic:     topic,
			Action:    mansTrunc(req.Action, 255),
		})
		if err != nil {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"enabled": true,
				"ok":      false,
				"verdict": domainext.PrecheckVerdictAllow,
				"risk_bp": 0,
				"topic":   topic,
				"source":  "fail_open",
				"warning": err.Error(),
			})
			return
		}
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"enabled":       true,
			"ok":            res.OK,
			"topic":         topic,
			"verdict":       res.Verdict,
			"risk_bp":       res.RiskBP,
			"uncertainty_q": res.UncertaintyQ,
			"prior_hits":    res.PriorHits,
			"priors_loaded": res.PriorsLoaded,
			"jepa_loaded":   res.JEPALoaded,
			"antigens":      res.Antigens,
			"source":        res.Source,
		})
	})

	mux.HandleFunc("POST /tools/episodic.quarantine-review", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			WorkspaceID string `json:"workspace_id"`
			Op          string `json:"op"`
			ClaimID     uint64 `json:"claim_id"`
		}
		if !httputil.DecodeJSON(w, r, &req) {
			return
		}
		ws := strings.TrimSpace(req.WorkspaceID)
		if ws == "" {
			ws = strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
		}
		if ws == "" {
			ws = deps.workspaceID
		}
		if deps.mans == nil || deps.mans.v15 == nil {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"enabled": false,
				"ok":      true,
				"op":      req.Op,
				"claims":  []any{},
			})
			return
		}
		res, err := deps.mans.v15.QuarantineReview(r.Context(), domainext.QuarantineReviewRequest{
			Workspace: mansSlug(ws),
			Op:        strings.TrimSpace(req.Op),
			ClaimID:   req.ClaimID,
		})
		if err != nil {
			status := http.StatusBadGateway
			if strings.Contains(err.Error(), "invalid") || strings.Contains(err.Error(), "claim_id") {
				status = http.StatusBadRequest
			}
			httputil.WriteError(w, status, err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, res)
	})
}

func wireKanbanMansBriefs(
	deps coreDeps,
	agentCtx *kbhttp.AgentContextResourceHandlers,
	dispatch *kbhttp.CardTaskDispatchHandlers,
	swarmJSON *kbhttp.SwarmJSONHandlers,
) {
	if deps.mans == nil {
		return
	}
	if agentCtx != nil {
		agentCtx.WithEpisodicBrief(func(ctx context.Context, ws, _, id string) any {
			b := deps.mans.BuildEpisodicBrief(ctx, ws, id, id)
			if !b.Enabled {
				return nil
			}
			return b
		})
	}
	if dispatch != nil {
		dispatch.WithEpisodicBrief(func(ctx context.Context, ws, cardID, summary string) string {
			b := deps.mans.BuildEpisodicBrief(ctx, ws, summary, summary)
			return FormatEpisodicBriefMarkdown(b, mansID(ws+"-"+cardID))
		})
	}
	if swarmJSON != nil {
		swarmJSON.WithEpisodicBrief(func(ctx context.Context, ws, cardTaskID, branch string) string {
			b := deps.mans.BuildEpisodicBrief(ctx, ws, branch, cardTaskID+" "+branch)
			return FormatEpisodicBriefMarkdown(b, mansID(ws+"-"+cardTaskID))
		})
	}
}
