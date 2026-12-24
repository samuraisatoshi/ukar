// Package runbookapp orchestrates runbook use cases (EP-116).
package runbookapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

// Service is the application service for runbook management and run auditing.
type Service struct {
	store      runbook.RunbookStore
	audit      runbook.RunAuditStore
	summarizer LogCompleter   // optional; nil disables LLM summarization
	sumOpts    SummarizeOpts
	logger     *slog.Logger
	retentionDays int
}

// NewService constructs a Service backed by a runbook store and an audit store.
func NewService(store runbook.RunbookStore, audit runbook.RunAuditStore) *Service {
	return &Service{store: store, audit: audit, sumOpts: DefaultSummarizeOpts(), retentionDays: 3}
}

// WithRetentionDays sets the run-record lifetime in days (default 3). The most
// recent run per runbook is always kept regardless of age.
func (s *Service) WithRetentionDays(days int) *Service {
	if days > 0 {
		s.retentionDays = days
	}
	return s
}

// WithSummarizer wires an LLM log summarizer (Ollama gpt-oss). Optional: when
// unset, RecordRun persists log paths without generating summaries.
func (s *Service) WithSummarizer(comp LogCompleter, opts SummarizeOpts) *Service {
	s.summarizer = comp
	s.sumOpts = opts
	return s
}

// WithLogger wires a logger for async summarization diagnostics.
func (s *Service) WithLogger(l *slog.Logger) *Service {
	s.logger = l
	return s
}

func (s *Service) logf(msg string, args ...any) {
	if s.logger != nil {
		s.logger.Info(msg, args...)
	}
}

// Register validates and upserts a runbook (versioned). The step indexes are
// normalized to their positional order before persistence.
func (s *Service) Register(ctx context.Context, r runbook.Runbook) (runbook.Runbook, error) {
	for i := range r.Steps {
		r.Steps[i].Index = i
	}
	if err := r.Validate(); err != nil {
		return runbook.Runbook{}, fmt.Errorf("runbook_service: register: %w", err)
	}
	if err := s.validateChainRefs(ctx, r); err != nil {
		return runbook.Runbook{}, err
	}
	return s.store.Register(ctx, r)
}

// Show returns a single runbook.
func (s *Service) Show(ctx context.Context, workspaceID, id string) (runbook.Runbook, error) {
	return s.store.Get(ctx, workspaceID, id)
}

// List returns runbooks for a workspace.
func (s *Service) List(ctx context.Context, workspaceID string, activeOnly bool) ([]runbook.Runbook, error) {
	return s.store.List(ctx, workspaceID, activeOnly)
}

// Deactivate soft-deletes a runbook.
func (s *Service) Deactivate(ctx context.Context, workspaceID, id string) error {
	return s.store.Deactivate(ctx, workspaceID, id)
}

// DeleteRunbook physically removes a runbook (hard delete). Unlike Deactivate
// (soft), the row is gone. Used by the TUI Delete action and runbook.delete.
func (s *Service) DeleteRunbook(ctx context.Context, workspaceID, id string) error {
	return s.store.Delete(ctx, workspaceID, id)
}

// RecordRun persists an execution audit record posted by ukar-cli. When a
// summarizer is wired, it generates a per-step and an overall LLM summary from
// each step's on-disk log first (only summaries + log paths are persisted).
func (s *Service) RecordRun(ctx context.Context, rec runbook.RunRecord) error {
	if rec.ID == "" || rec.RunbookID == "" {
		return fmt.Errorf("runbook_service: record run: id and runbook_id are required")
	}
	// Persist immediately (log paths, no summaries) so the caller never blocks
	// on the slow LLM. Summaries are filled asynchronously and updated in place.
	if err := s.audit.RecordRun(ctx, rec); err != nil {
		return err
	}
	s.pruneOldRuns(ctx, rec.WorkspaceID, rec.RunbookID)
	if s.summarizer != nil && hasLogs(rec) {
		go s.summarizeAsync(rec)
	}
	return nil
}

// pruneOldRuns enforces the run-record lifetime (retentionDays), always keeping
// the most recent run, and removes the pruned runs' log directories from disk.
// Best-effort: failures never affect the run.
func (s *Service) pruneOldRuns(ctx context.Context, workspaceID, runbookID string) {
	days := s.retentionDays
	if days <= 0 {
		days = 3
	}
	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	dirs, err := s.audit.PruneRuns(ctx, workspaceID, runbookID, cutoff)
	if err != nil {
		s.logf("runbook: prune failed", "runbook", runbookID, "err", err.Error())
		return
	}
	for _, d := range dirs {
		_ = os.RemoveAll(d)
	}
	if len(dirs) > 0 {
		s.logf("runbook: pruned old runs", "runbook", runbookID, "dirs", len(dirs))
	}
}

// summarizeAsync runs after RecordRun returns, using a fresh (request-independent)
// context so LLM latency never affects the client. Best-effort.
func (s *Service) summarizeAsync(rec runbook.RunRecord) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	s.logf("runbook: summarize start", "run", rec.ID, "steps", len(rec.Steps))
	s.summarizeRun(ctx, &rec)
	if err := s.audit.UpdateSummaries(ctx, rec); err != nil {
		s.logf("runbook: update summaries failed", "run", rec.ID, "err", err.Error())
		return
	}
	s.logf("runbook: summarize done", "run", rec.ID)
}

func hasLogs(rec runbook.RunRecord) bool {
	for _, st := range rec.Steps {
		if st.LogPath != "" {
			return true
		}
	}
	return false
}

// summarizeRun fills each step's Summary from its log and an overall run Summary.
// Summarization failures degrade gracefully (never fail the run record).
func (s *Service) summarizeRun(ctx context.Context, rec *runbook.RunRecord) {
	var lines []string
	for i := range rec.Steps {
		st := &rec.Steps[i]
		if st.LogPath == "" {
			continue
		}
		desc := fmt.Sprintf("step %d (%s)", st.Index, st.Target)
		sum, err := SummarizeLog(ctx, s.summarizer, st.LogPath, desc, s.sumOpts)
		if err != nil {
			s.logf("runbook: step summarize failed", "run", rec.ID, "step", st.Index, "err", err.Error())
			st.Summary = "(sumarização indisponível — ver " + st.LogPath + ")"
			continue
		}
		st.Summary = sum
		lines = append(lines, fmt.Sprintf("- %s [%s]: %s", desc, st.Status, firstLine(sum)))
	}
	if len(lines) == 0 {
		return
	}
	prompt := fmt.Sprintf("Consolide num resumo curto (PT-BR) o resultado geral do runbook %q (status %s), a partir dos resumos por step:\n%s",
		rec.RunbookID, rec.Status, strings.Join(lines, "\n"))
	if overall, err := s.summarizer.Complete(ctx, prompt); err == nil {
		rec.Summary = strings.TrimSpace(overall)
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// ListRuns returns recent execution audit records.
func (s *Service) ListRuns(ctx context.Context, workspaceID, runbookID string, limit int) ([]runbook.RunRecord, error) {
	return s.audit.ListRuns(ctx, workspaceID, runbookID, limit)
}

// ListByType returns runbooks of the given type in a workspace. An empty type
// returns all (no filter). Filtering is in-memory — a workspace holds few
// runbooks — so the store port stays minimal.
func (s *Service) ListByType(ctx context.Context, workspaceID string, t runbook.RunbookType, activeOnly bool) ([]runbook.Runbook, error) {
	all, err := s.store.List(ctx, workspaceID, activeOnly)
	if err != nil {
		return nil, err
	}
	if t == "" {
		return all, nil
	}
	out := make([]runbook.Runbook, 0, len(all))
	for _, r := range all {
		if r.Type == t {
			out = append(out, r)
		}
	}
	return out, nil
}

// ListTypes returns the canonical runbook types and their usage descriptions.
func (s *Service) ListTypes() []runbook.TypeInfo {
	return runbook.CanonicalTypes()
}

// validateChainRefs ensures every chained runbook exists in the workspace,
// surfacing a clear error (with the closest existing id) instead of leaving a
// dangling reference that would only fail at execution time.
func (s *Service) validateChainRefs(ctx context.Context, r runbook.Runbook) error {
	for _, l := range r.Chain {
		_, err := s.store.Get(ctx, r.WorkspaceID, l.RunbookID)
		if err == nil {
			continue
		}
		if !errors.Is(err, runbook.ErrRunbookNotFound) {
			return err
		}
		if sug := s.closestRunbookID(ctx, r.WorkspaceID, l.RunbookID); sug != "" {
			return fmt.Errorf("%w: references unknown runbook %q (did you mean %q?)", runbook.ErrInvalidChain, l.RunbookID, sug)
		}
		return fmt.Errorf("%w: references unknown runbook %q", runbook.ErrInvalidChain, l.RunbookID)
	}
	return nil
}

// closestRunbookID returns the workspace runbook id most similar to target, or
// "" when nothing is close enough (edit distance within half the target length).
func (s *Service) closestRunbookID(ctx context.Context, workspaceID, target string) string {
	all, err := s.store.List(ctx, workspaceID, false)
	if err != nil {
		return ""
	}
	best, bestDist := "", 1<<30
	for _, r := range all {
		if d := levenshtein(target, r.ID); d < bestDist {
			best, bestDist = r.ID, d
		}
	}
	if best != "" && bestDist <= len(target)/2+1 {
		return best
	}
	return ""
}

func levenshtein(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// PruneOpts controls runbook cleanup. Only runbooks of Type are candidates
// (default one-shot — disposables); a candidate is pruned when it has already
// been executed (>=1 run) OR is older than OlderThanDays. Hard deletes them
// physically; otherwise they are deactivated (soft, reversible).
type PruneOpts struct {
	Type          runbook.RunbookType
	OlderThanDays int
	Hard          bool
}

// PruneRunbooks cleans up disposable (one-shot) runbooks per opts and returns
// the pruned ids. Best-effort per runbook: a failure on one is logged and
// skipped, never aborting the sweep. workspace-reusable runbooks are never
// touched (Type is the safety gate).
func (s *Service) PruneRunbooks(ctx context.Context, workspaceID string, opts PruneOpts) ([]string, error) {
	t := opts.Type
	if t == "" {
		t = runbook.TypeOneShot
	}
	days := opts.OlderThanDays
	if days <= 0 {
		days = 7
	}
	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour)

	all, err := s.store.List(ctx, workspaceID, false)
	if err != nil {
		return nil, err
	}
	var pruned []string
	for _, r := range all {
		if r.Type != t {
			continue
		}
		executed := false
		if runs, e := s.audit.ListRuns(ctx, workspaceID, r.ID, 1); e == nil && len(runs) > 0 {
			executed = true
		}
		if !executed && !r.CreatedAt.Before(cutoff) {
			continue // neither executed nor old enough → keep
		}
		var perr error
		if opts.Hard {
			perr = s.store.Delete(ctx, workspaceID, r.ID)
		} else {
			perr = s.store.Deactivate(ctx, workspaceID, r.ID)
		}
		if perr != nil {
			s.logf("runbook: prune failed", "runbook", r.ID, "err", perr.Error())
			continue
		}
		pruned = append(pruned, r.ID)
	}
	return pruned, nil
}
