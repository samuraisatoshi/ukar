package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	domainext "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

const (
	mansGovDedupeTTL        = 5 * time.Minute
	mansGovDedupeCap        = 512
	mansPrecompactDigestCap = 256
	mansKanbanRuleText      = "Live card status comes from UKAR Kanban (call kanban_card-get). MANS stores durable decisions, discarded hypotheses, failure causes, checkpoints, and governance antigens only."
)

var mansDesignInvariants = []string{
	"Follow DDD and hexagonal layers strictly.",
	"Keep every source file at 540 lines or less.",
	"Use typed Ukar MCP tools and run domainmap_rag-search before file_read-section.",
}

// mansCardLister reads live mutable card state from UKAR Kanban (Rule #1).
type mansCardLister interface {
	ListCards(ctx context.Context, f kanban.CardFilter) ([]kanban.Card, error)
}

// mansSessionReader reads and saves UKAR session checkpoints.
type mansSessionReader interface {
	ListCheckpoints(ctx context.Context, sessionID string) ([]ctxdomain.Checkpoint, error)
	SaveCheckpoint(ctx context.Context, sessionID, content, currentAction, planState string) (ctxdomain.Checkpoint, error)
}

// mansNoteReader reads session notes (decisions and blockers).
type mansNoteReader interface {
	SearchContext(ctx context.Context, workspaceID, query string, opts ctxdomain.SearchOpts) ([]ctxdomain.Note, error)
}

// mansAttemptReader reads recent failed attempts (discarded hypotheses and causes).
type mansAttemptReader interface {
	ListRecent(ctx context.Context, workspaceID string, f ctxdomain.FailedAttemptFilter) ([]ctxdomain.FailedAttempt, error)
}

type mansGovDeps struct {
	mans        *mansRuntime
	cards       mansCardLister
	sessions    mansSessionReader
	notes       mansNoteReader
	attempts    mansAttemptReader
	workspaceID string
	now         func() time.Time
}

type mansGovDeduper struct {
	mu          sync.Mutex
	violations  map[string]time.Time
	checkpoints map[string]string
}

func newMansGovDeduper() *mansGovDeduper {
	return &mansGovDeduper{
		violations:  make(map[string]time.Time),
		checkpoints: make(map[string]string),
	}
}

func (d *mansGovDeduper) allowViolation(key string, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if last, ok := d.violations[key]; ok && now.Sub(last) < mansGovDedupeTTL {
		return false
	}
	if len(d.violations) >= mansGovDedupeCap {
		for k, t := range d.violations {
			if now.Sub(t) >= mansGovDedupeTTL {
				delete(d.violations, k)
			}
		}
		if len(d.violations) >= mansGovDedupeCap {
			clear(d.violations)
		}
	}
	d.violations[key] = now
	return true
}

func (d *mansGovDeduper) shouldFlushCheckpoint(scopeKey, digest string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if prev, ok := d.checkpoints[scopeKey]; ok && prev == digest {
		return false
	}
	if len(d.checkpoints) >= mansPrecompactDigestCap {
		clear(d.checkpoints)
	}
	d.checkpoints[scopeKey] = digest
	return true
}

// checkpointTopic builds a stable MANS topic per card or session (Rule #2).
// Always <= 63 bytes and compatible with episode_recall(topic, query="", max_hits=1).
func checkpointTopic(cardID, sessionID string) string {
	const prefix = "checkpoint/"
	target := mansFirstNonEmpty(cardID, sessionID, "workspace")
	slug := mansSlug(target)
	if slug == "" {
		slug = "workspace"
	}
	maxSlug := 63 - len(prefix)
	if len(slug) > maxSlug {
		slug = strings.TrimRight(slug[:maxSlug], "-_")
	}
	if slug == "" {
		slug = "workspace"
	}
	return prefix + slug
}

// governanceTopic maps a blocked policy or gate to a reusable canonical MANS topic.
func governanceTopic(policyID, gateType string) string {
	combined := strings.ToLower(strings.TrimSpace(policyID) + " " + strings.TrimSpace(gateType))
	switch {
	case strings.Contains(combined, "loc") || strings.Contains(combined, "540") || strings.Contains(combined, "line-limit"):
		return "design-file-loc-cap"
	case strings.Contains(combined, "arch") || strings.Contains(combined, "hex") ||
		strings.Contains(combined, "review") || strings.Contains(combined, "antagonist") ||
		strings.Contains(combined, "layer") || strings.Contains(combined, "ddd"):
		return "design-hexagonal-layers"
	case strings.Contains(combined, "card") || strings.Contains(combined, "doing") ||
		strings.Contains(combined, "icg") || strings.Contains(combined, "coverage") ||
		strings.Contains(combined, "kanban"):
		return "governance-card-gate"
	case strings.Contains(combined, "redirect") || strings.Contains(combined, "native") ||
		strings.Contains(combined, "search") || strings.Contains(combined, "read") ||
		strings.Contains(combined, "edit") || strings.Contains(combined, "write") ||
		strings.Contains(combined, "bash") || strings.Contains(combined, "tool") ||
		strings.Contains(combined, "oracle") || strings.Contains(combined, "rag"):
		return "governance-tool-routing"
	default:
		return "governance-policy"
	}
}

type govViolationReq struct {
	WorkspaceID string `json:"workspace_id"`
	SessionID   string `json:"session_id"`
	CardID      string `json:"card_id"`
	PolicyID    string `json:"policy_id"`
	GateType    string `json:"gate_type"`
	ToolName    string `json:"tool_name"`
	Summary     string `json:"summary"`
	Detail      string `json:"detail"`
}

type reanchorBriefReq struct {
	WorkspaceID string `json:"workspace_id"`
	SessionID   string `json:"session_id"`
	CardID      string `json:"card_id"`
}

type liveCardRef struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

func resolveGovWorkspace(r *http.Request, bodyWS, fallback string) string {
	return mansFirstNonEmpty(bodyWS, r.Header.Get("X-Ukar-Workspace"), fallback)
}

func cleanLines(items []string, maxItems, maxBytes int) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		s := mansTrunc(strings.Join(strings.Fields(raw), " "), maxBytes)
		if s == "" {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
		if len(out) >= maxItems {
			break
		}
	}
	return out
}

func registerMansGovernanceEndpoints(d mansGovDeps, mux *http.ServeMux) {
	if d.now == nil {
		d.now = func() time.Time { return time.Now().UTC() }
	}
	deduper := newMansGovDeduper()

	mux.HandleFunc("POST /tools/episodic.precompact-flush", handlePrecompactFlush(d, deduper))
	mux.HandleFunc("POST /tools/episodic.governance-violation", handleGovernanceViolation(d, deduper))
	mux.HandleFunc("POST /tools/episodic.reanchor-brief", handleReanchorBrief(d))
}

func handleGovernanceViolation(d mansGovDeps, deduper *mansGovDeduper) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req govViolationReq
		if !httputil.DecodeJSON(w, r, &req) {
			return
		}
		ws := mansSlug(resolveGovWorkspace(r, req.WorkspaceID, d.workspaceID))
		policyID := mansFirstNonEmpty(req.PolicyID, req.GateType, "policy")
		topic := governanceTopic(policyID, req.GateType)
		if ws == "" || strings.TrimSpace(req.Summary) == "" {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "recorded": false, "topic": topic})
			return
		}
		now := d.now()
		dedupeKey := ws + "|" + req.SessionID + "|" + topic + "|" + policyID
		if !deduper.allowViolation(dedupeKey, now) {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "recorded": false, "deduplicated": true, "topic": topic})
			return
		}
		if d.mans == nil {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": false, "recorded": false, "topic": topic})
			return
		}
		agID := mansID("ag-gov-" + mansShortHash(ws, topic, policyID))
		problem := mansTrunc(mansFirstNonEmpty(req.ToolName, req.GateType, policyID)+": "+policyID, 383)
		detail := mansTrunc(mansFirstNonEmpty(req.Detail, req.Summary), 383)
		idem := mansID("gv-" + mansShortHash(ws, req.SessionID, topic, policyID, now.Format("200601021504")))
		seg := domainext.SegmentRecordRequest{
			CorrelationID:  mansID("corr-" + idem),
			IdempotencyKey: idem,
			Workspace:      ws,
			EpistemicGrade: domainext.GradeObservedFact,
			Provenance: &domainext.EpisodicProvenance{
				CardID:       mansID(req.CardID),
				SessionID:    mansID(req.SessionID),
				EvidenceHash: mansEvidenceHash(ws, policyID, req.GateType, req.Summary),
			},
			Topic:         topic,
			CardID:        mansID(req.CardID),
			Kind:          "failed_attempt",
			Outcome:       "failed",
			Problem:       problem,
			FailedAttempt: detail,
			AntigenID:     agID,
		}
		d.mans.enqueue("segment_record.governance_violation", func(ctx context.Context) {
			if resp, err := d.mans.port.SegmentRecord(ctx, seg); err == nil {
				d.mans.rememberEpisodeFor(ctx, ws, "ws:"+ws, topic, resp.EpisodeID)
				if req.CardID != "" {
					d.mans.rememberAntigenFor(ctx, ws, req.CardID, topic, agID)
				}
			} else {
				d.mans.warn("governance violation", ws, err)
			}
		})
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"enabled":    true,
			"recorded":   true,
			"topic":      topic,
			"antigen_id": agID,
		})
	}
}

func handleReanchorBrief(d mansGovDeps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req reanchorBriefReq
		if !httputil.DecodeJSON(w, r, &req) {
			return
		}
		rawWS := resolveGovWorkspace(r, req.WorkspaceID, d.workspaceID)
		ws := mansSlug(rawWS)
		liveCards := fetchLiveDoingCards(r.Context(), d.cards, rawWS)
		cardID := strings.TrimSpace(req.CardID)
		if cardID == "" && len(liveCards) > 0 {
			cardID = liveCards[0].ID
		}
		cpTopic := checkpointTopic(cardID, req.SessionID)

		var latestCP string
		var antigens []string
		var resident string
		enabled := d.mans != nil && ws != ""
		if enabled {
			callCtx, cancel := context.WithTimeout(r.Context(), domainext.DefaultEpisodicRecallTimeoutMS*time.Millisecond)
			defer cancel()

			// Rule #2 + Rule #4: strict reverse chronological lookup with query="" and max_hits=1.
			// Never use mode="pointers" on MANS v0.16.1.
			if cpRec, err := d.mans.port.EpisodeRecall(callCtx, domainext.EpisodeRecallRequest{
				CorrelationID:  mansID("rcp-" + mansShortHash(ws, cpTopic)),
				Workspace:      ws,
				EpistemicGrade: domainext.GradeObservedFact,
				Topic:          cpTopic,
				Query:          "",
				MaxHits:        1,
				MaxBytes:       512,
			}); err == nil && cpRec.OK && len(cpRec.Episodes) > 0 {
				ep := cpRec.Episodes[0]
				latestCP = mansTrunc(mansFirstNonEmpty(ep.Note, ep.Lesson, ep.Summary), 280)
			}

			topicHint := "governance-tool-routing"
			if len(liveCards) > 0 && liveCards[0].Title != "" {
				topicHint = liveCards[0].Title
			}
			brief := d.mans.BuildEpisodicBrief(callCtx, ws, topicHint, topicHint)
			antigens = append(antigens, brief.ActiveAntigens...)
			resident = mansTrunc(brief.ResidentSummary, 220)
			if topicHint != "governance-tool-routing" && len(antigens) < 4 {
				govBrief := d.mans.BuildEpisodicBrief(callCtx, ws, "governance-tool-routing", "governance-tool-routing")
				antigens = append(antigens, govBrief.ActiveAntigens...)
				if resident == "" {
					resident = mansTrunc(govBrief.ResidentSummary, 220)
				}
			}
			antigens = cleanLines(antigens, 4, 140)
		}

		md := renderReanchorMarkdown(liveCards, latestCP, antigens, resident)
		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"ok":                true,
			"enabled":           enabled,
			"live_cards":        liveCards,
			"kanban_rule":       mansKanbanRuleText,
			"checkpoint_topic":  cpTopic,
			"latest_checkpoint": latestCP,
			"active_antigens":   antigens,
			"resident_summary":  resident,
			"invariants":        mansDesignInvariants,
			"markdown":          md,
		})
	}
}

func fetchLiveDoingCards(ctx context.Context, cards mansCardLister, rawWS string) []liveCardRef {
	if cards == nil || strings.TrimSpace(rawWS) == "" {
		return nil
	}
	list, err := cards.ListCards(ctx, kanban.CardFilter{WorkspaceID: rawWS, Status: kanban.StatusDoing})
	if err != nil {
		return nil
	}
	out := make([]liveCardRef, 0, len(list))
	for _, c := range list {
		out = append(out, liveCardRef{
			ID:     c.ID,
			Title:  mansTrunc(c.Title, 80),
			Status: string(c.Status),
		})
		if len(out) >= 4 {
			break
		}
	}
	return out
}

func renderReanchorMarkdown(liveCards []liveCardRef, latestCP string, antigens []string, resident string) string {
	var sb strings.Builder
	sb.WriteString("## Post-compaction re-anchor\n")
	if len(liveCards) > 0 {
		items := make([]string, 0, len(liveCards))
		for _, c := range liveCards {
			items = append(items, fmt.Sprintf("%s (%s: %s)", c.ID, c.Status, c.Title))
		}
		fmt.Fprintf(&sb, "- Live Kanban doing: %s\n", strings.Join(items, "; "))
	} else {
		sb.WriteString("- Live Kanban doing: none\n")
	}
	sb.WriteString("- Verify live card state with `kanban_card-get`. Do not trust memory for column status.\n")
	if latestCP != "" {
		fmt.Fprintf(&sb, "- Latest MANS checkpoint: %s\n", latestCP)
	}
	for _, ag := range antigens {
		fmt.Fprintf(&sb, "- Active antigen: %s\n", ag)
	}
	if resident != "" {
		fmt.Fprintf(&sb, "- Resident lesson: %s\n", resident)
	}
	sb.WriteString("- Invariants: DDD/Hexagonal layers; <= 540 LOC/file; typed Ukar MCP tools + domainmap_rag-search before file_read-section.")
	return mansTrunc(sb.String(), 700)
}

// EnqueueDDRFinalized records only terminal DDR outcomes in MANS
// (live -> decision, rejected -> failed_attempt). Mutable review state stays in PostgreSQL.
func (r *mansRuntime) EnqueueDDRFinalized(workspaceID string, d kanban.DDR) {
	if r == nil {
		return
	}
	ws := mansSlug(workspaceID)
	if ws == "" || strings.TrimSpace(d.ID) == "" {
		return
	}
	var kind, outcome string
	switch d.Status {
	case kanban.DDRStatusLive:
		kind, outcome = "decision", "succeeded"
	case kanban.DDRStatusRejected:
		kind, outcome = "failed_attempt", "failed"
	default:
		return
	}
	topic := domainext.CanonicalTopic("ddr", d.ID, d.Title)
	evHash := mansEvidenceHash(ws, d.ID, string(d.Status), d.ContentHash)
	req := domainext.SegmentRecordRequest{
		CorrelationID:   mansID("corr-ddr-" + mansShortHash(ws, d.ID, string(d.Status))),
		IdempotencyKey:  mansID("ddr-" + mansShortHash(ws, d.ID, string(d.Status), evHash)),
		Workspace:       ws,
		EpistemicGrade:  domainext.GradeObservedFact,
		Provenance:      &domainext.EpisodicProvenance{CardID: mansID(d.CardID), EvidenceHash: evHash},
		Topic:           topic,
		CardID:          mansID(d.CardID),
		Kind:            kind,
		Outcome:         outcome,
		WorkingSolution: mansTrunc(d.Title+": "+d.Decision, 383),
		Lesson:          mansTrunc(mansFirstNonEmpty(d.ReviewNote, d.Rationale, d.Title), 383),
	}
	r.enqueue("segment_record.ddr_finalized", func(ctx context.Context) {
		if _, err := r.port.SegmentRecord(ctx, req); err != nil {
			r.warn("segment_record ddr_finalized", ws, err)
		}
	})
}
