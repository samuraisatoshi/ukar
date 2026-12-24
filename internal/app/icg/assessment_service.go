package icgapp

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// ScheduleAssessment registers or updates a periodic compliance evaluation
// schedule for a (workspace, env) pair. When autoDiscover is true, the
// ticker runs icg.discover for the env before each eval (EP-112 W3).
func (s *Service) ScheduleAssessment(ctx context.Context, workspaceID, env string, intervalMinutes int, autoDiscover bool) (icg.Assessment, error) {
	if workspaceID == "" {
		return icg.Assessment{}, fmt.Errorf("%w: workspace_id is required", icg.ErrInvalidWorkspaceID)
	}
	if env == "" {
		return icg.Assessment{}, fmt.Errorf("icg: env is required")
	}
	if intervalMinutes <= 0 {
		return icg.Assessment{}, fmt.Errorf("icg: interval_minutes must be > 0")
	}
	now := time.Now()
	a := icg.Assessment{
		WorkspaceID:     workspaceID,
		Env:             env,
		IntervalMinutes: intervalMinutes,
		NextRunAt:       now.Add(time.Duration(intervalMinutes) * time.Minute),
		Active:          true,
		AutoDiscover:    autoDiscover,
		UpdatedAt:       now,
	}
	if err := s.store.UpsertAssessment(ctx, a); err != nil {
		return icg.Assessment{}, err
	}
	return s.store.GetAssessment(ctx, workspaceID, env)
}

// AssessmentStatus returns the current assessment schedule and last-run
// info for a (workspace, env) pair.
func (s *Service) AssessmentStatus(ctx context.Context, workspaceID, env string) (icg.Assessment, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return icg.Assessment{}, err
	}
	if env == "" {
		return icg.Assessment{}, fmt.Errorf("icg: env is required")
	}
	return s.store.GetAssessment(ctx, workspaceID, env)
}

// RunDueAssessments executes compliance evaluation for all active schedules
// (across every workspace) where next_run_at <= now. When violations are
// found the gate is automatically closed. Called by the ticker goroutine.
func (s *Service) RunDueAssessments(ctx context.Context) {
	assessments, err := s.store.ListActiveAssessments(ctx)
	if err != nil {
		slog.Error("icg assessment ticker: list failed", "err", err)
		return
	}
	now := time.Now()
	for _, a := range assessments {
		if a.NextRunAt.After(now) {
			continue
		}
		// EP-112 W3: optionally refresh the graph from live infra before evaluating.
		if a.AutoDiscover {
			if _, dErr := s.Discover(ctx, a.WorkspaceID, "gcp", "", a.Env, nil, false); dErr != nil {
				slog.Warn("icg assessment ticker: auto-discover failed", "workspace_id", a.WorkspaceID, "env", a.Env, "err", dErr)
			}
		}
		report, evalErr := s.ComplianceEval(ctx, a.WorkspaceID, "assessment-ticker:"+a.Env, a.Env, "")
		if evalErr != nil {
			slog.Error("icg assessment ticker: eval failed", "workspace_id", a.WorkspaceID, "env", a.Env, "err", evalErr)
		} else if report.Violations > 0 {
			// Auto-close the gate so the kanban guardrail blocks card moves.
			reason := fmt.Sprintf("ticker: %d violation(s) detected in env=%s", report.Violations, a.Env)
			gate := icg.Gate{WorkspaceID: a.WorkspaceID, Env: a.Env, Status: icg.GateClosed, BlockedReason: reason}
			if gErr := s.store.UpsertGate(ctx, gate); gErr != nil {
				slog.Error("icg assessment ticker: gate close failed", "workspace_id", a.WorkspaceID, "env", a.Env, "err", gErr)
			} else {
				slog.Warn("icg assessment ticker: gate closed", "workspace_id", a.WorkspaceID, "env", a.Env, "violations", report.Violations)
			}
		}
		next := now.Add(time.Duration(a.IntervalMinutes) * time.Minute)
		a.LastRunAt = &now
		a.NextRunAt = next
		if upsertErr := s.store.UpsertAssessment(ctx, a); upsertErr != nil {
			slog.Error("icg assessment ticker: update failed", "workspace_id", a.WorkspaceID, "env", a.Env, "err", upsertErr)
		}
	}
}

// StartAssessmentTicker launches a background goroutine that calls RunDueAssessments every minute.
// The goroutine exits when ctx is cancelled (server shutdown).
func StartAssessmentTicker(ctx context.Context, svc *Service) {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				svc.RunDueAssessments(ctx)
			}
		}
	}()
}
