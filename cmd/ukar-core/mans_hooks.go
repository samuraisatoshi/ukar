package main

import (
	"context"
	"strconv"
	"strings"
	"time"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	domainext "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	kbdomain "github.com/samuraisatoshi/ukar/internal/domain/kb"
)

func clampDurationSec(started, ended time.Time) int {
	if started.IsZero() {
		return 0
	}
	if ended.IsZero() {
		ended = time.Now().UTC()
	}
	sec := int(ended.Sub(started).Seconds())
	if sec < 1 {
		return 1
	}
	if sec > 86400 {
		return 86400
	}
	return sec
}

func cardCanonicalTopic(card kanban.Card) string {
	wt := ""
	if card.Metadata != nil {
		wt = card.Metadata["work_type"]
	}
	return domainext.CanonicalTopic(wt, card.EpicID, card.Title, card.Description)
}

// EnqueueFailedAttempt records a failed attempt and registers its antigen_id for later resolution.
func (r *mansRuntime) EnqueueFailedAttempt(res ctxdomain.AttemptRecordResult) {
	if r == nil {
		return
	}
	a := res.Attempt
	ws := mansSlug(a.WorkspaceID)
	if ws == "" {
		return
	}
	topic := domainext.CanonicalTopic(a.PremiseID, a.Approach, a.ErrorSummary)
	antigenID := mansID("ag-" + mansFirstNonEmpty(a.CardID, topic) + "-" + mansShortHash(a.ErrorFingerprint, a.Approach))
	req := domainext.SegmentRecordRequest{
		CorrelationID:  mansID("corr-fa-" + mansShortHash(ws, a.ID)),
		IdempotencyKey: mansID("fa-" + mansShortHash(ws, a.ID, a.ErrorFingerprint)),
		Workspace:      ws,
		EpistemicGrade: domainext.GradeObservedFact,
		Provenance: &domainext.EpisodicProvenance{
			CardID:       mansID(a.CardID),
			TaskID:       mansID(a.TaskID),
			SessionID:    mansID(a.SessionID),
			EvidenceHash: mansEvidenceHash(a.ID, a.ErrorFingerprint),
		},
		Topic:         topic,
		CardID:        mansID(a.CardID),
		Kind:          "failed_attempt",
		Outcome:       "failed",
		Problem:       mansTrunc(a.Approach, 383),
		FailedAttempt: mansTrunc(a.ErrorSummary, 383),
		AntigenID:     antigenID,
	}
	r.enqueue("segment_record.failed_attempt", func(ctx context.Context) {
		resp, err := r.port.SegmentRecord(ctx, req)
		if err != nil {
			r.warn("segment_record failed_attempt", ws, err)
			return
		}
		r.rememberEpisodeFor(ctx, ws, "ws:"+ws, topic, resp.EpisodeID)
		if a.CardID != "" {
			r.rememberEpisodeFor(ctx, ws, "card:"+a.CardID, topic, resp.EpisodeID)
			r.rememberAntigenFor(ctx, ws, a.CardID, topic, antigenID)
		}
		if a.SessionID != "" {
			r.rememberEpisodeFor(ctx, ws, "session:"+a.SessionID, topic, resp.EpisodeID)
		}
	})
}

// EnqueueCardDone records a completed card solution and resolves any recorded antigens for that card.
func (r *mansRuntime) EnqueueCardDone(workspaceID string, card kanban.Card) {
	if r == nil {
		return
	}
	ws := mansSlug(workspaceID)
	if ws == "" || strings.TrimSpace(card.ID) == "" {
		return
	}
	topic := cardCanonicalTopic(card)
	solution := strings.TrimSpace(card.Title)
	if d := strings.TrimSpace(card.Description); d != "" {
		solution = solution + ": " + d
	}
	var criteria []string
	for _, cr := range card.Criteria {
		if cr.Met && strings.TrimSpace(cr.Description) != "" {
			criteria = append(criteria, strings.TrimSpace(cr.Description))
		}
	}
	lesson := mansFirstNonEmpty(strings.Join(criteria, "; "), card.Title)
	evHash := mansEvidenceHash(ws, card.ID, card.Title, lesson)
	prov := &domainext.EpisodicProvenance{
		SprintID:     mansID(card.SprintID),
		CardID:       mansID(card.ID),
		EvidenceHash: evHash,
	}
	req := domainext.SegmentRecordRequest{
		CorrelationID:   mansID("corr-cd-" + mansShortHash(ws, card.ID)),
		IdempotencyKey:  mansID("cd-" + mansShortHash(ws, card.ID, evHash)),
		Workspace:       ws,
		EpistemicGrade:  domainext.GradeObservedFact,
		Provenance:      prov,
		Topic:           topic,
		SprintID:        mansID(card.SprintID),
		CardID:          mansID(card.ID),
		Kind:            "working_solution",
		Outcome:         "succeeded",
		WorkingSolution: mansTrunc(solution, 383),
		Lesson:          mansTrunc(lesson, 383),
		DurationSec:     clampDurationSec(card.StartedAt, card.DoneAt),
	}
	summary := mansTrunc(mansFirstNonEmpty(card.Title, "Resolved by "+card.ID), 127)
	posID := mansID("card-" + card.ID)
	r.enqueue("segment_record.card_done", func(ctx context.Context) {
		resp, err := r.port.SegmentRecord(ctx, req)
		if err != nil {
			r.warn("segment_record card_done", ws, err)
		} else {
			r.rememberEpisodeFor(ctx, ws, "ws:"+ws, topic, resp.EpisodeID)
			r.rememberEpisodeFor(ctx, ws, "card:"+card.ID, topic, resp.EpisodeID)
		}
		for _, agID := range r.popAntigensFor(ctx, ws, card.ID) {
			resReq := domainext.AntigenResolveRequest{
				CorrelationID:     mansID("corr-ag-" + mansShortHash(ws, card.ID, agID)),
				IdempotencyKey:    mansID("agres-" + mansShortHash(ws, card.ID, agID)),
				Workspace:         ws,
				EpistemicGrade:    domainext.GradeObservedFact,
				Provenance:        prov,
				AntigenID:         agID,
				PositivePatternID: posID,
				Specialty:         mansID(topic),
				SolutionSummary:   summary,
			}
			if _, aerr := r.port.AntigenResolve(ctx, resReq); aerr != nil {
				r.warn("antigen_resolve", ws, aerr)
			}
		}
	})
}

// EnqueueKBEntry records a newly added workspace KB entry as an episodic lesson.
func (r *mansRuntime) EnqueueKBEntry(entry kbdomain.KBEntry) {
	if r == nil {
		return
	}
	ws := mansSlug(entry.WorkspaceID)
	if ws == "" {
		return
	}
	topicParts := append([]string{}, entry.Tags...)
	topicParts = append(topicParts, entry.Problem, entry.Solution)
	topic := domainext.CanonicalTopic(topicParts...)
	evHash := mansEvidenceHash(ws, entry.ID, entry.Problem, entry.Solution)
	req := domainext.SegmentRecordRequest{
		CorrelationID:  mansID("corr-kb-" + mansShortHash(ws, entry.ID)),
		IdempotencyKey: mansID("kb-" + mansShortHash(ws, entry.ID, evHash)),
		Workspace:      ws,
		EpistemicGrade: domainext.GradeObservedFact,
		Provenance: &domainext.EpisodicProvenance{
			EvidenceHash: evHash,
		},
		Topic:           topic,
		Kind:            "lesson",
		Outcome:         "succeeded",
		Problem:         mansTrunc(entry.Problem, 383),
		WorkingSolution: mansTrunc(entry.Solution, 383),
		Lesson:          mansTrunc(entry.Solution, 383),
	}
	r.enqueue("segment_record.kb_add", func(ctx context.Context) {
		resp, err := r.port.SegmentRecord(ctx, req)
		if err != nil {
			r.warn("segment_record kb_add", ws, err)
			return
		}
		r.rememberEpisodeFor(ctx, ws, "ws:"+ws, topic, resp.EpisodeID)
	})
}

// EnqueueSessionFinish triggers episodic consolidation + sleep on session completion.
func (r *mansRuntime) EnqueueSessionFinish(sess ctxdomain.Session) {
	outcome := inferConsolidateOutcome(sess.Summary)
	topic := domainext.CanonicalTopic(sess.Purpose, sess.Summary)
	r.enqueueConsolidate(sess.WorkspaceID, "session", sess.ID, "session:"+sess.ID, topic, sess.Summary, outcome, &domainext.EpisodicProvenance{
		SessionID:    mansID(sess.ID),
		EvidenceHash: mansEvidenceHash(sess.WorkspaceID, sess.ID, sess.Summary),
	})
}

// EnqueueSprintClose triggers episodic consolidation + sleep on sprint close.
func (r *mansRuntime) EnqueueSprintClose(workspaceID string, sp kanban.Sprint) {
	outcome := inferConsolidateOutcome(sp.Goal)
	if sp.Status == kanban.SprintCancelled {
		outcome = "failed"
	}
	topic := domainext.CanonicalTopic(sp.Name, sp.Goal)
	r.enqueueConsolidate(workspaceID, "sprint", sp.ID, "ws:"+mansSlug(workspaceID), topic, sp.Goal, outcome, &domainext.EpisodicProvenance{
		SprintID:     mansID(sp.ID),
		EvidenceHash: mansEvidenceHash(workspaceID, sp.ID, sp.Goal),
	})
}

func inferConsolidateOutcome(summary string) string {
	s := strings.ToLower(summary)
	if strings.Contains(s, "failed") || strings.Contains(s, "aborted") || strings.Contains(s, "cancelled") {
		return "failed"
	}
	if strings.Contains(s, "blocked") || strings.Contains(s, "partial") || strings.Contains(s, "reopen") || strings.Contains(s, "revised") {
		return "revised"
	}
	return "succeeded"
}

func (r *mansRuntime) enqueueConsolidate(workspaceID, kind, triggerID, scopeKey, topic, recipe, outcome string, prov *domainext.EpisodicProvenance) {
	if r == nil {
		return
	}
	ws := mansSlug(workspaceID)
	if ws == "" {
		return
	}
	if outcome != "succeeded" && outcome != "failed" && outcome != "revised" {
		outcome = "succeeded"
	}
	r.enqueue("episode_consolidate."+kind, func(ctx context.Context) {
		epID := r.currentEpisodeFor(ctx, ws, scopeKey)
		if epID < 1 {
			epID = r.currentEpisodeFor(ctx, ws, "ws:"+ws)
		}
		if epID < 1 {
			return
		}
		req := domainext.EpisodeConsolidateRequest{
			CorrelationID:    mansID("corr-cons-" + mansShortHash(ws, kind, triggerID)),
			IdempotencyKey:   mansID("cons-" + mansShortHash(ws, kind, triggerID, strconv.FormatInt(epID, 10))),
			Workspace:        ws,
			EpistemicGrade:   domainext.GradeObservedFact,
			Provenance:       prov,
			EpisodeID:        epID,
			Topic:            mansTrunc(mansFirstNonEmpty(topic, "general"), 63),
			Recipe:           mansTrunc(recipe, 127),
			Outcome:          outcome,
			RunSleep:         true,
			MaxResidentBytes: 2048,
		}
		if _, err := r.port.EpisodeConsolidate(ctx, req); err != nil {
			r.warn("episode_consolidate", ws, err)
		}
	})
}

func (r *mansRuntime) onFailedAttempt(_ context.Context, res ctxdomain.AttemptRecordResult) {
	r.EnqueueFailedAttempt(res)
}

func (r *mansRuntime) onSessionFinish(_ context.Context, sess ctxdomain.Session) {
	r.EnqueueSessionFinish(sess)
}

func (r *mansRuntime) onCardDone(_ context.Context, ws string, c kanban.Card) {
	r.EnqueueCardDone(ws, c)
}
