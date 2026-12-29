package main

import (
	"context"
	"strconv"
	"strings"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	domainext "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	kbdomain "github.com/samuraisatoshi/ukar/internal/domain/kb"
)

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
	antigenID := mansID("ag-" + mansFirstNonEmpty(a.CardID, ws) + "-" + mansShortHash(a.ErrorFingerprint, a.Approach))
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
		Topic:         mansTrunc(mansFirstNonEmpty(a.CardID, a.Approach), 63),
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
		r.rememberEpisode(ws, resp.EpisodeID)
		if a.CardID != "" {
			r.rememberAntigen(ws, a.CardID, antigenID)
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
		Topic:           mansTrunc(card.ID, 63),
		SprintID:        mansID(card.SprintID),
		CardID:          mansID(card.ID),
		Kind:            "working_solution",
		Outcome:         "succeeded",
		WorkingSolution: mansTrunc(solution, 383),
		Lesson:          mansTrunc(lesson, 383),
	}
	summary := mansTrunc(mansFirstNonEmpty(card.Title, "Resolved by "+card.ID), 127)
	posID := mansID("card-" + card.ID)
	r.enqueue("segment_record.card_done", func(ctx context.Context) {
		resp, err := r.port.SegmentRecord(ctx, req)
		if err != nil {
			r.warn("segment_record card_done", ws, err)
		} else {
			r.rememberEpisode(ws, resp.EpisodeID)
		}
		for _, agID := range r.popAntigens(ws, card.ID) {
			resReq := domainext.AntigenResolveRequest{
				CorrelationID:     mansID("corr-ag-" + mansShortHash(ws, card.ID, agID)),
				IdempotencyKey:    mansID("agres-" + mansShortHash(ws, card.ID, agID)),
				Workspace:         ws,
				EpistemicGrade:    domainext.GradeObservedFact,
				Provenance:        prov,
				AntigenID:         agID,
				PositivePatternID: posID,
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
	evHash := mansEvidenceHash(ws, entry.ID, entry.Problem, entry.Solution)
	req := domainext.SegmentRecordRequest{
		CorrelationID:  mansID("corr-kb-" + mansShortHash(ws, entry.ID)),
		IdempotencyKey: mansID("kb-" + mansShortHash(ws, entry.ID, evHash)),
		Workspace:      ws,
		EpistemicGrade: domainext.GradeObservedFact,
		Provenance: &domainext.EpisodicProvenance{
			EvidenceHash: evHash,
		},
		Topic:           mansTrunc(mansFirstNonEmpty(entry.ID, entry.Problem), 63),
		Kind:            "kb_lesson",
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
		r.rememberEpisode(ws, resp.EpisodeID)
	})
}

// EnqueueSessionFinish triggers episodic consolidation + sleep on session completion.
func (r *mansRuntime) EnqueueSessionFinish(sess ctxdomain.Session) {
	r.enqueueConsolidate(sess.WorkspaceID, "session", sess.ID, sess.Purpose, sess.Summary, &domainext.EpisodicProvenance{
		SessionID:    mansID(sess.ID),
		EvidenceHash: mansEvidenceHash(sess.WorkspaceID, sess.ID, sess.Summary),
	})
}

// EnqueueSprintClose triggers episodic consolidation + sleep on sprint close.
func (r *mansRuntime) EnqueueSprintClose(workspaceID string, sp kanban.Sprint) {
	r.enqueueConsolidate(workspaceID, "sprint", sp.ID, sp.Name, sp.Goal, &domainext.EpisodicProvenance{
		SprintID:     mansID(sp.ID),
		EvidenceHash: mansEvidenceHash(workspaceID, sp.ID, sp.Goal),
	})
}

func (r *mansRuntime) enqueueConsolidate(workspaceID, kind, triggerID, topic, recipe string, prov *domainext.EpisodicProvenance) {
	if r == nil {
		return
	}
	ws := mansSlug(workspaceID)
	if ws == "" {
		return
	}
	r.enqueue("episode_consolidate."+kind, func(ctx context.Context) {
		epID := r.currentEpisode(ws)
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
			Topic:            mansTrunc(mansFirstNonEmpty(topic, triggerID), 63),
			Recipe:           mansTrunc(recipe, 127),
			Outcome:          "succeeded",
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
