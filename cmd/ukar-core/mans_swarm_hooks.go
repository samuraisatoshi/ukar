package main

import (
	"context"
	"strings"

	domainext "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	sessionqadomain "github.com/samuraisatoshi/ukar/internal/domain/sessionqa"
)

// EnqueueSwarmFail records a failed swarm worker outcome immediately with an antigen ID
// so sibling workers in the same run can see the failure before retrying.
func (r *mansRuntime) EnqueueSwarmFail(workspaceID, runID, workerID, cardRef, reason string, durationSec int) {
	if r == nil {
		return
	}
	ws := mansSlug(workspaceID)
	if ws == "" || strings.TrimSpace(workerID) == "" {
		return
	}
	topic := domainext.CanonicalTopic(reason, "swarm-runtime")
	antigenID := mansID("ag-sw-" + mansFirstNonEmpty(cardRef, workerID) + "-" + mansShortHash(runID, reason))
	req := domainext.SegmentRecordRequest{
		CorrelationID:  mansID("corr-swf-" + mansShortHash(ws, runID, workerID)),
		IdempotencyKey: mansID("swf-" + mansShortHash(ws, runID, workerID, reason)),
		Workspace:      ws,
		EpistemicGrade: domainext.GradeObservedFact,
		Provenance: &domainext.EpisodicProvenance{
			CardID:       mansID(cardRef),
			SessionID:    mansID(runID),
			EvidenceHash: mansEvidenceHash(ws, runID, workerID, reason),
		},
		Topic:         topic,
		CardID:        mansID(cardRef),
		Kind:          "failed_attempt",
		Outcome:       "failed",
		Problem:       mansTrunc("swarm worker "+workerID+" failed", 383),
		FailedAttempt: mansTrunc(reason, 383),
		AntigenID:     antigenID,
		DurationSec:   durationSec,
	}
	r.enqueue("segment_record.swarm_fail", func(ctx context.Context) {
		resp, err := r.port.SegmentRecord(ctx, req)
		if err != nil {
			r.warn("segment_record swarm_fail", ws, err)
			return
		}
		r.rememberEpisodeFor(ctx, ws, "ws:"+ws, topic, resp.EpisodeID)
		r.rememberEpisodeFor(ctx, ws, "run:"+runID, topic, resp.EpisodeID)
		if cardRef != "" {
			r.rememberAntigenFor(ctx, ws, cardRef, topic, antigenID)
		}
	})
}

// EnqueueSwarmComplete stages an unverified swarm worker completion as QUARANTINED
// until cardtask validation or an independent verdict promotes the work.
func (r *mansRuntime) EnqueueSwarmComplete(workspaceID, runID, workerID, cardRef string, durationSec int) {
	if r == nil {
		return
	}
	ws := mansSlug(workspaceID)
	if ws == "" || strings.TrimSpace(workerID) == "" {
		return
	}
	topic := domainext.CanonicalTopic("swarm-runtime", cardRef)
	req := domainext.SegmentRecordRequest{
		CorrelationID:  mansID("corr-swc-" + mansShortHash(ws, runID, workerID)),
		IdempotencyKey: mansID("swc-" + mansShortHash(ws, runID, workerID)),
		Workspace:      ws,
		EpistemicGrade: domainext.GradeQuarantined,
		Provenance: &domainext.EpisodicProvenance{
			CardID:       mansID(cardRef),
			SessionID:    mansID(runID),
			EvidenceHash: mansEvidenceHash(ws, runID, workerID, cardRef),
		},
		Topic:           topic,
		CardID:          mansID(cardRef),
		Kind:            "working_solution",
		Outcome:         "succeeded",
		WorkingSolution: mansTrunc("swarm worker "+workerID+" completed; pending validation", 128),
		DurationSec:     durationSec,
	}
	r.enqueue("segment_record.swarm_complete", func(ctx context.Context) {
		if _, err := r.port.SegmentRecord(ctx, req); err != nil {
			r.warn("segment_record swarm_complete", ws, err)
		}
	})
}

// EnqueueTaskValidate records measured cardtask validation outcomes and resolves antigens on pass.
func (r *mansRuntime) EnqueueTaskValidate(workspaceID, taskID, cardID, topicHint string, approved bool, report string, durationSec int) {
	if r == nil {
		return
	}
	ws := mansSlug(workspaceID)
	if ws == "" || strings.TrimSpace(taskID) == "" {
		return
	}
	topic := domainext.CanonicalTopic(topicHint, report)
	evHash := mansEvidenceHash(ws, taskID, report)
	prov := &domainext.EpisodicProvenance{
		CardID:       mansID(cardID),
		TaskID:       mansID(taskID),
		EvidenceHash: evHash,
	}
	if !approved {
		antigenID := mansID("ag-val-" + taskID + "-" + mansShortHash(report))
		req := domainext.SegmentRecordRequest{
			CorrelationID:  mansID("corr-vf-" + mansShortHash(ws, taskID, evHash)),
			IdempotencyKey: mansID("vf-" + mansShortHash(ws, taskID, evHash)),
			Workspace:      ws,
			EpistemicGrade: domainext.GradeObservedFact,
			Provenance:     prov,
			Topic:          topic,
			CardID:         mansID(cardID),
			Kind:           "failed_attempt",
			Outcome:        "failed",
			FailedAttempt:  mansTrunc(report, 383),
			AntigenID:      antigenID,
			DurationSec:    durationSec,
		}
		r.enqueue("segment_record.validate_fail", func(ctx context.Context) {
			resp, err := r.port.SegmentRecord(ctx, req)
			if err != nil {
				r.warn("segment_record validate_fail", ws, err)
				return
			}
			r.rememberEpisodeFor(ctx, ws, "ws:"+ws, topic, resp.EpisodeID)
			if cardID != "" {
				r.rememberAntigenFor(ctx, ws, cardID, topic, antigenID)
			}
		})
		return
	}
	req := domainext.SegmentRecordRequest{
		CorrelationID:   mansID("corr-vp-" + mansShortHash(ws, taskID, evHash)),
		IdempotencyKey:  mansID("vp-" + mansShortHash(ws, taskID, evHash)),
		Workspace:       ws,
		EpistemicGrade:  domainext.GradeObservedFact,
		Provenance:      prov,
		Topic:           topic,
		CardID:          mansID(cardID),
		Kind:            "working_solution",
		Outcome:         "succeeded",
		WorkingSolution: mansTrunc(mansFirstNonEmpty(report, "validated "+taskID), 383),
		DurationSec:     durationSec,
	}
	r.enqueue("segment_record.validate_pass", func(ctx context.Context) {
		resp, err := r.port.SegmentRecord(ctx, req)
		if err != nil {
			r.warn("segment_record validate_pass", ws, err)
		} else {
			r.rememberEpisodeFor(ctx, ws, "ws:"+ws, topic, resp.EpisodeID)
		}
		if cardID == "" {
			return
		}
		for _, agID := range r.popAntigensFor(ctx, ws, cardID) {
			_, aerr := r.port.AntigenResolve(ctx, domainext.AntigenResolveRequest{
				CorrelationID:     mansID("corr-vag-" + mansShortHash(ws, cardID, agID)),
				IdempotencyKey:    mansID("vag-" + mansShortHash(ws, cardID, agID)),
				Workspace:         ws,
				EpistemicGrade:    domainext.GradeObservedFact,
				Provenance:        prov,
				AntigenID:         agID,
				PositivePatternID: mansID("task-" + taskID),
				Specialty:         mansID(topic),
				SolutionSummary:   mansTrunc("Validated by "+taskID, 127),
			})
			if aerr != nil {
				r.warn("antigen_resolve validate_pass", ws, aerr)
			}
		}
	})
}

// EnqueuePatchVerdict records an independent Author != Judge verdict in MANS.
func (r *mansRuntime) EnqueuePatchVerdict(workspaceID string, v kanban.StackVerdict) {
	if r == nil {
		return
	}
	ws := mansSlug(workspaceID)
	if ws == "" || strings.TrimSpace(v.ID) == "" {
		return
	}
	topic := domainext.CanonicalTopic(v.LiveProof, "review-gate")
	evHash := mansEvidenceHash(ws, v.ID, v.CommitSHA, v.PatchID)
	prov := &domainext.EpisodicProvenance{
		CardID:       mansID(v.CardID),
		EvidenceHash: evHash,
	}
	passed := strings.EqualFold(string(v.Verdict), string(kanban.VerdictPass))
	kind, outcome := "working_solution", "succeeded"
	antigenID := ""
	failedAttempt := ""
	working := mansTrunc(mansFirstNonEmpty(v.LiveProof, "Independent pass "+v.PatchID), 383)
	if !passed {
		kind, outcome = "failed_attempt", "failed"
		antigenID = mansID("ag-vd-" + mansFirstNonEmpty(v.CardID, v.PatchID) + "-" + mansShortHash(v.CommitSHA))
		failedAttempt = mansTrunc(mansFirstNonEmpty(v.LiveProof, "Independent review failed "+v.PatchID), 383)
		working = ""
	}
	req := domainext.SegmentRecordRequest{
		CorrelationID:   mansID("corr-vd-" + mansShortHash(ws, v.ID)),
		IdempotencyKey:  mansID("vd-" + mansShortHash(ws, v.ID, string(v.Verdict))),
		Workspace:       ws,
		EpistemicGrade:  domainext.GradeObservedFact,
		Provenance:      prov,
		Topic:           topic,
		CardID:          mansID(v.CardID),
		Kind:            kind,
		Outcome:         outcome,
		FailedAttempt:   failedAttempt,
		WorkingSolution: working,
		AntigenID:       antigenID,
	}
	r.enqueue("segment_record.patch_verdict", func(ctx context.Context) {
		resp, err := r.port.SegmentRecord(ctx, req)
		if err != nil {
			r.warn("segment_record patch_verdict", ws, err)
			return
		}
		r.rememberEpisodeFor(ctx, ws, "ws:"+ws, topic, resp.EpisodeID)
		if !passed && v.CardID != "" && antigenID != "" {
			r.rememberAntigenFor(ctx, ws, v.CardID, topic, antigenID)
		}
	})
}

// EnqueueQADecision records an answered/decided session QA ruling as an episodic decision.
func (r *mansRuntime) EnqueueQADecision(workspaceID string, item sessionqadomain.QAItem) {
	if r == nil || strings.TrimSpace(item.Decision) == "" {
		return
	}
	ws := mansSlug(workspaceID)
	if ws == "" {
		return
	}
	topic := domainext.CanonicalTopic(item.Channel, item.Question, item.Decision)
	evHash := mansEvidenceHash(ws, item.EntryID, item.Decision)
	req := domainext.SegmentRecordRequest{
		CorrelationID:  mansID("corr-qa-" + mansShortHash(ws, item.EntryID, evHash)),
		IdempotencyKey: mansID("qa-" + mansShortHash(ws, item.EntryID, evHash)),
		Workspace:      ws,
		EpistemicGrade: domainext.GradeObservedFact,
		Provenance: &domainext.EpisodicProvenance{
			EvidenceHash: evHash,
		},
		Topic:   topic,
		Kind:    "decision",
		Outcome: "succeeded",
		Problem: mansTrunc(item.Question, 383),
		Lesson:  mansTrunc(item.Decision, 383),
	}
	r.enqueue("segment_record.qa_decide", func(ctx context.Context) {
		resp, err := r.port.SegmentRecord(ctx, req)
		if err != nil {
			r.warn("segment_record qa_decide", ws, err)
			return
		}
		r.rememberEpisodeFor(ctx, ws, "ws:"+ws, topic, resp.EpisodeID)
	})
}
