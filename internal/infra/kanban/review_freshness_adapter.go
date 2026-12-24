package kbinfra

import (
	"context"
	"time"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
)

// analyzeQuerier is the subset of dmapp.AnalyzeJobManager used here.
type analyzeQuerier interface {
	Status(jobID, workspaceID string) (dmapp.AnalyzeJobView, bool)
}

// ragIndexQuerier is the subset of dmapp.RAGIndexJobManager used here.
type ragIndexQuerier interface {
	Status(jobID, workspaceID string) (dmapp.RAGIndexJobView, bool)
}

// ReviewFreshnessAdapter implements kbapp.ReviewFreshnessPort by querying the
// in-memory analyze and RAG index job managers, with a PG fallback so the gate
// remains effective after ukar-core restarts (CD-919).
// See: vault://12-Scope-Docs/CD-887-review-gate-domainmap-rag-vault.md
type ReviewFreshnessAdapter struct {
	analyzeJobs  analyzeQuerier
	ragIndexJobs ragIndexQuerier
	timestamps   dmapp.JobTimestampStore // optional PG fallback for post-restart
	workspaceID  string
}

// NewReviewFreshnessAdapter wires an adapter for the given workspace.
func NewReviewFreshnessAdapter(
	analyzeJobs analyzeQuerier,
	ragIndexJobs ragIndexQuerier,
	workspaceID string,
) *ReviewFreshnessAdapter {
	return &ReviewFreshnessAdapter{
		analyzeJobs:  analyzeJobs,
		ragIndexJobs: ragIndexJobs,
		workspaceID:  workspaceID,
	}
}

// WithTimestampStore attaches a PG store used as fallback when in-memory job
// state is absent (e.g. after an ukar-core restart). Returns receiver for chaining.
func (a *ReviewFreshnessAdapter) WithTimestampStore(store dmapp.JobTimestampStore) *ReviewFreshnessAdapter {
	a.timestamps = store
	return a
}

// CheckFreshness returns the names of stale artifacts for the workspace.
// An artifact is stale when its last run finished BEFORE `since`.
//
// Resolution order per artifact:
//  1. In-memory job manager (present across normal operation).
//  2. PG timestamp store (populated by job managers; survives restarts).
//  3. Treat as fresh when both are absent (non-blocking fallback).
func (a *ReviewFreshnessAdapter) CheckFreshness(ctx context.Context, workspaceID string, since time.Time) ([]string, error) {
	ws := workspaceID
	if ws == "" {
		ws = a.workspaceID
	}
	var missing []string

	if stale, err := a.isStale(ctx, ws, dmapp.JobTypeAnalyze, since,
		func() (time.Time, bool) {
			v, ok := a.analyzeJobs.Status("", ws)
			if !ok || v.FinishedAt.IsZero() {
				return time.Time{}, false
			}
			return v.FinishedAt, true
		},
	); err != nil {
		return nil, err
	} else if stale {
		missing = append(missing, "domainmap-analyze")
	}

	if stale, err := a.isStale(ctx, ws, dmapp.JobTypeRAGIndex, since,
		func() (time.Time, bool) {
			v, ok := a.ragIndexJobs.Status("", ws)
			if !ok || v.FinishedAt.IsZero() {
				return time.Time{}, false
			}
			return v.FinishedAt, true
		},
	); err != nil {
		return nil, err
	} else if stale {
		missing = append(missing, "rag-index")
	}

	return missing, nil
}

// isStale resolves the last FinishedAt for a job type and returns whether it
// predates since. Returns (false, nil) when no timestamp is available
// (non-blocking: treat as fresh). Falls back to PG when in-memory misses.
func (a *ReviewFreshnessAdapter) isStale(
	ctx context.Context,
	workspaceID, jobType string,
	since time.Time,
	memLookup func() (time.Time, bool),
) (bool, error) {
	if t, ok := memLookup(); ok {
		return t.Before(since), nil
	}
	if a.timestamps == nil {
		return false, nil
	}
	t, ok, err := a.timestamps.GetFinishedAt(ctx, workspaceID, jobType)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, nil
	}
	return t.Before(since), nil
}
