package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	domainext "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

type precompactFlushReq struct {
	WorkspaceID          string   `json:"workspace_id"`
	SessionID            string   `json:"session_id"`
	CardID               string   `json:"card_id"`
	TopicHint            string   `json:"topic_hint"`
	Decisions            []string `json:"decisions"`
	DiscardedHypotheses  []string `json:"discarded_hypotheses"`
	FailureCauses        []string `json:"failure_causes"`
	InvestigationSummary string   `json:"investigation_summary"`
}

func formatCheckpointNote(now time.Time, summary string, decisions, discarded, causes []string) string {
	parts := []string{
		fmt.Sprintf("[%s] status=paused", now.UTC().Format(time.RFC3339)),
	}
	if summary != "" {
		parts = append(parts, "investigation="+summary)
	}
	if len(decisions) > 0 {
		parts = append(parts, "decisions="+strings.Join(decisions, "; "))
	}
	if len(discarded) > 0 {
		parts = append(parts, "discarded="+strings.Join(discarded, "; "))
	}
	if len(causes) > 0 {
		parts = append(parts, "causes="+strings.Join(causes, "; "))
	}
	return mansTrunc(strings.Join(parts, " | "), 383)
}

func firstOrEmpty(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return items[0]
}

func harvestPrecompactContext(r *http.Request, d mansGovDeps, rawWS string, req precompactFlushReq) ([]string, []string, []string, string) {
	decisions := cleanLines(req.Decisions, 4, 240)
	discarded := cleanLines(req.DiscardedHypotheses, 4, 240)
	causes := cleanLines(req.FailureCauses, 4, 240)
	summary := mansTrunc(strings.Join(strings.Fields(req.InvestigationSummary), " "), 240)
	explicitSummary := summary != ""

	if d.notes != nil && (len(decisions) == 0 || len(causes) == 0) {
		if notes, err := d.notes.SearchContext(r.Context(), rawWS, "", ctxdomain.SearchOpts{}); err == nil {
			for _, n := range notes {
				if req.SessionID != "" && n.SessionID != "" && n.SessionID != req.SessionID {
					continue
				}
				switch n.Type {
				case ctxdomain.NoteTypeDecision:
					if len(req.Decisions) == 0 {
						decisions = append(decisions, n.Content)
					}
				case ctxdomain.NoteTypeBlocker:
					if len(req.FailureCauses) == 0 {
						causes = append(causes, n.Content)
					}
				}
			}
		}
		decisions = cleanLines(decisions, 4, 240)
		causes = cleanLines(causes, 4, 240)
	}
	if d.attempts != nil && (len(discarded) == 0 || len(causes) == 0) {
		if atts, err := d.attempts.ListRecent(r.Context(), rawWS, ctxdomain.FailedAttemptFilter{
			SessionID: req.SessionID,
			CardID:    req.CardID,
			Limit:     6,
		}); err == nil {
			for _, a := range atts {
				if len(req.DiscardedHypotheses) == 0 && strings.TrimSpace(a.Approach) != "" {
					discarded = append(discarded, a.Approach+" -> "+a.ErrorSummary)
				}
				if len(req.FailureCauses) == 0 && strings.TrimSpace(a.ErrorSummary) != "" {
					causes = append(causes, a.ErrorSummary)
				}
			}
		}
		discarded = cleanLines(discarded, 4, 240)
		causes = cleanLines(causes, 4, 240)
	}
	if d.sessions != nil && req.SessionID != "" {
		if cps, err := d.sessions.ListCheckpoints(r.Context(), req.SessionID); err == nil && len(cps) > 0 {
			latest := cps[len(cps)-1]
			if !explicitSummary {
				summary = mansTrunc(strings.Join(strings.Fields(mansFirstNonEmpty(latest.CurrentAction, latest.Content)), " "), 240)
			} else if latest.Content != summary {
				_, _ = d.sessions.SaveCheckpoint(r.Context(), req.SessionID, summary, "precompact", "")
			}
		} else if explicitSummary {
			_, _ = d.sessions.SaveCheckpoint(r.Context(), req.SessionID, summary, "precompact", "")
		}
	}
	return decisions, discarded, causes, summary
}

func handlePrecompactFlush(d mansGovDeps, deduper *mansGovDeduper) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req precompactFlushReq
		if !httputil.DecodeJSON(w, r, &req) {
			return
		}
		rawWS := resolveGovWorkspace(r, req.WorkspaceID, d.workspaceID)
		ws := mansSlug(rawWS)
		if ws == "" {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "skipped": true, "reason": "workspace_unresolved"})
			return
		}

		decisions, discarded, causes, summary := harvestPrecompactContext(r, d, rawWS, req)
		canonicalTopic := domainext.CanonicalTopic(req.TopicHint, summary, firstOrEmpty(decisions), firstOrEmpty(causes))
		cpTopic := checkpointTopic(req.CardID, req.SessionID)

		// Rule #3: never emit empty/boilerplate compaction flushes or outcome="open".
		hasDurable := len(decisions) > 0 || len(discarded) > 0 || len(causes) > 0 || summary != ""
		if !hasDurable {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"ok":                 true,
				"skipped":            true,
				"reason":             "no_durable_content",
				"canonical_topic":    canonicalTopic,
				"checkpoint_topic":   cpTopic,
				"flushed_decisions":  0,
				"flushed_failures":   0,
				"flushed_checkpoint": false,
			})
			return
		}

		contentDigest := mansShortHash(
			ws, req.CardID, canonicalTopic, summary,
			strings.Join(decisions, "|"), strings.Join(discarded, "|"), strings.Join(causes, "|"),
		)
		scopeKey := ws + "|" + mansFirstNonEmpty(req.CardID, req.SessionID, "ws")
		if !deduper.shouldFlushCheckpoint(scopeKey, contentDigest) {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"ok":                 true,
				"deduplicated":       true,
				"canonical_topic":    canonicalTopic,
				"checkpoint_topic":   cpTopic,
				"flushed_decisions":  0,
				"flushed_failures":   0,
				"flushed_checkpoint": false,
			})
			return
		}

		if d.mans == nil {
			httputil.WriteJSON(w, http.StatusOK, map[string]any{
				"ok":                 true,
				"enabled":            false,
				"canonical_topic":    canonicalTopic,
				"checkpoint_topic":   cpTopic,
				"flushed_decisions":  0,
				"flushed_failures":   0,
				"flushed_checkpoint": false,
			})
			return
		}

		now := d.now()
		prov := &domainext.EpisodicProvenance{
			CardID:       mansID(req.CardID),
			SessionID:    mansID(req.SessionID),
			EvidenceHash: mansEvidenceHash(ws, req.SessionID, req.CardID, contentDigest),
		}
		turnKey := mansShortHash(ws, req.SessionID, req.CardID, contentDigest)

		flushedDec := 0
		for i, dec := range decisions {
			idem := mansID(fmt.Sprintf("pc-dec-%s-%d", turnKey, i))
			seg := domainext.SegmentRecordRequest{
				CorrelationID:   mansID("corr-" + idem),
				IdempotencyKey:  idem,
				Workspace:       ws,
				EpistemicGrade:  domainext.GradeObservedFact,
				Provenance:      prov,
				Topic:           canonicalTopic,
				CardID:          mansID(req.CardID),
				Kind:            "decision",
				Outcome:         "succeeded",
				WorkingSolution: mansTrunc(dec, 383),
				Lesson:          mansTrunc(dec, 383),
			}
			d.mans.enqueue("segment_record.precompact_decision", func(ctx context.Context) {
				if resp, err := d.mans.port.SegmentRecord(ctx, seg); err == nil {
					d.mans.rememberEpisodeFor(ctx, ws, "ws:"+ws, canonicalTopic, resp.EpisodeID)
				} else {
					d.mans.warn("precompact decision", ws, err)
				}
			})
			flushedDec++
		}

		failures := cleanLines(append(append([]string{}, discarded...), causes...), 4, 300)
		flushedFail := 0
		for i, failTxt := range failures {
			idem := mansID(fmt.Sprintf("pc-fail-%s-%d", turnKey, i))
			agID := mansID("ag-pc-" + mansShortHash(ws, canonicalTopic, failTxt))
			seg := domainext.SegmentRecordRequest{
				CorrelationID:  mansID("corr-" + idem),
				IdempotencyKey: idem,
				Workspace:      ws,
				EpistemicGrade: domainext.GradeObservedFact,
				Provenance:     prov,
				Topic:          canonicalTopic,
				CardID:         mansID(req.CardID),
				Kind:           "failed_attempt",
				Outcome:        "failed",
				Problem:        mansTrunc(mansFirstNonEmpty(summary, "Pre-compact investigation"), 383),
				FailedAttempt:  mansTrunc(failTxt, 383),
				AntigenID:      agID,
			}
			d.mans.enqueue("segment_record.precompact_failure", func(ctx context.Context) {
				if resp, err := d.mans.port.SegmentRecord(ctx, seg); err == nil {
					d.mans.rememberEpisodeFor(ctx, ws, "ws:"+ws, canonicalTopic, resp.EpisodeID)
					if req.CardID != "" {
						d.mans.rememberAntigenFor(ctx, ws, req.CardID, canonicalTopic, agID)
					}
				} else {
					d.mans.warn("precompact failure", ws, err)
				}
			})
			flushedFail++
		}

		// Rule #2: write timestamped pause checkpoint under stable topic checkpoint/<card-or-session>.
		cpNote := formatCheckpointNote(now, summary, decisions, discarded, causes)
		cpIdem := mansID("pc-cp-" + turnKey)
		cpSeg := domainext.SegmentRecordRequest{
			CorrelationID:  mansID("corr-" + cpIdem),
			IdempotencyKey: cpIdem,
			Workspace:      ws,
			EpistemicGrade: domainext.GradeObservedFact,
			Provenance:     prov,
			Topic:          cpTopic,
			CardID:         mansID(req.CardID),
			Kind:           "lesson",
			Outcome:        "revised",
			Note:           cpNote,
			Lesson:         cpNote,
		}
		d.mans.enqueue("segment_record.precompact_checkpoint", func(ctx context.Context) {
			if resp, err := d.mans.port.SegmentRecord(ctx, cpSeg); err == nil {
				d.mans.rememberEpisodeFor(ctx, ws, "cp:"+cpTopic, cpTopic, resp.EpisodeID)
			} else {
				d.mans.warn("precompact checkpoint", ws, err)
			}
		})

		httputil.WriteJSON(w, http.StatusOK, map[string]any{
			"ok":                 true,
			"enabled":            true,
			"canonical_topic":    canonicalTopic,
			"checkpoint_topic":   cpTopic,
			"flushed_decisions":  flushedDec,
			"flushed_failures":   flushedFail,
			"flushed_checkpoint": true,
		})
	}
}
