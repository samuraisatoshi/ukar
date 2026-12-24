// Package kbapp implements the KB application service that orchestrates
// knowledge-base lifecycle (add, publish, deprecate, update, search) and
// keeps the dual RAG index (problem + solution documents) in sync.
// It depends only on domain ports; no concrete infrastructure is imported here.
//
// Layering: internal/domain/kb (ports) → internal/app/kb (use-case) → wire at
// composition root. This package MUST NOT import internal/infra.
package kbapp

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kb"
)

// RAGIndexer is the minimal port required by KBService to index and delete
// knowledge-base documents from the vector store. Implementations live in
// internal/infra and are wired at the composition root.
//
// Index upserts a single document identified by docID into the workspace-scoped
// vector store. Delete removes a document; implementations that do not yet
// support deletion must log the call and return nil (no-op) — they must not
// return an error that would abort the deprecate flow.
//
// Search returns the IDs of the top-k most similar documents within workspaceID.
// The return type is []string (document IDs) so the caller can hydrate entries
// from the KB repository without coupling this port to domrag types.
type RAGIndexer interface {
	// Index adds or replaces a document in the vector store.
	Index(ctx context.Context, docID, workspaceID, text string) error

	// Delete removes a document from the vector store. If the vector backend
	// does not support deletion the implementation must no-op and return nil.
	Delete(ctx context.Context, docID string) error

	// Search performs semantic similarity search and returns up to k document
	// IDs ranked by relevance descending.
	Search(ctx context.Context, workspaceID, query string, k int) ([]string, error)
}

// CandidateDetector is the narrow port KBService needs to run skill-candidate
// detection on a freshly published entry — satisfied structurally by
// skillforgeapp.CandidateDetectionService (CD-SKILLFORGE-DOMAIN-DETECTION).
// Detect is expected to be best-effort: implementations must log and swallow
// their own transient errors (LLM/embedding backend failures) rather than
// returning them, since Publish must always succeed regardless of detection
// outcome.
type CandidateDetector interface {
	Detect(ctx context.Context, entry kb.KBEntry) error
}

// KBService orchestrates KB lifecycle and dual-RAG indexing. It is the single
// application-layer use case for the knowledge-base bounded context.
type KBService struct {
	repo              kb.KBRepository
	rag               RAGIndexer
	logger            *slog.Logger
	candidateDetector CandidateDetector
	onAdd             func(context.Context, kb.KBEntry)
}

// NewKBService constructs a KBService. repo and rag are required; logger may be
// nil (a default slog logger is used in that case).
func NewKBService(repo kb.KBRepository, rag RAGIndexer, logger *slog.Logger) *KBService {
	if logger == nil {
		logger = slog.Default()
	}
	return &KBService{repo: repo, rag: rag, logger: logger}
}

// SetCandidateDetector wires the skill-candidate detection hook
// (CD-SKILLFORGE-DOMAIN-DETECTION). nil is a deliberate incremental-rollout
// choice, not a bug: until this is wired at the composition root, Publish
// runs exactly as before — detection is a purely additive, best-effort
// side-effect that never changes Publish's return value or error behavior.
func (s *KBService) SetCandidateDetector(cd CandidateDetector) { s.candidateDetector = cd }

// SetOnAdd registers an optional best-effort callback invoked after Add persists an entry.
func (s *KBService) SetOnAdd(fn func(context.Context, kb.KBEntry)) { s.onAdd = fn }

// ── Write operations ──────────────────────────────────────────────────────────

// Add persists a new draft KBEntry. The entry must already be in draft status
// (enforced by kb.NewKBEntry). Returns the stored entry with server-assigned
// timestamps.
func (s *KBService) Add(ctx context.Context, entry kb.KBEntry) (kb.KBEntry, error) {
	if entry.Status != kb.KBDraft {
		return kb.KBEntry{}, fmt.Errorf("kbapp: Add requires a draft entry; got status=%q", entry.Status)
	}
	stored, err := s.repo.Add(ctx, entry)
	if err != nil {
		return kb.KBEntry{}, fmt.Errorf("kbapp: Add: %w", err)
	}
	if s.onAdd != nil {
		s.onAdd(ctx, stored)
	}
	return stored, nil
}

// Publish transitions a draft entry to published and synchronously indexes two
// RAG documents: one for the problem and one for the solution+rationale+context.
// Both Index calls must succeed; if either fails the error is returned (the
// repo.Publish is already committed — callers may retry).
func (s *KBService) Publish(ctx context.Context, id string) (kb.KBEntry, error) {
	entry, err := s.repo.Get(ctx, id)
	if err != nil {
		return kb.KBEntry{}, fmt.Errorf("kbapp: Publish get: %w", err)
	}
	if entry.Status != kb.KBDraft {
		return kb.KBEntry{}, fmt.Errorf("kbapp: Publish: %w", kb.ErrInvalidTransition)
	}

	if err := s.repo.Publish(ctx, id); err != nil {
		return kb.KBEntry{}, fmt.Errorf("kbapp: Publish repo: %w", err)
	}

	entry.Status = kb.KBPublished

	// Best-effort skill-candidate detection (CD-SKILLFORGE-DOMAIN-DETECTION):
	// runs BEFORE reindex so the embedding search below never matches this
	// entry against itself (it is not yet in the RAG index). Any error is
	// logged and swallowed — detection must never abort a publish.
	if s.candidateDetector != nil {
		if err := s.candidateDetector.Detect(ctx, entry); err != nil {
			s.logger.Warn("kbapp: Publish candidate detection failed", "id", id, "err", err)
		}
	}

	if err := s.reindex(ctx, entry); err != nil {
		return kb.KBEntry{}, fmt.Errorf("kbapp: Publish: %w", err)
	}
	return entry, nil
}

// Deprecate removes the RAG documents (best-effort, errors logged) and then
// transitions the entry from published to deprecated in the repository.
// Returns ErrInvalidTransition when the entry is not currently published.
func (s *KBService) Deprecate(ctx context.Context, id string) error {
	if err := s.rag.Delete(ctx, id+":problem"); err != nil {
		s.logger.Warn("kbapp: Deprecate failed to delete problem RAG doc", "id", id, "err", err)
	}
	if err := s.rag.Delete(ctx, id+":solution"); err != nil {
		s.logger.Warn("kbapp: Deprecate failed to delete solution RAG doc", "id", id, "err", err)
	}
	if err := s.repo.Deprecate(ctx, id); err != nil {
		return fmt.Errorf("kbapp: Deprecate: %w", err)
	}
	return nil
}

// Update replaces mutable fields on a draft or published entry (CD-KB-TIP-CRUD):
// published knowledge can be corrected in place rather than via the destructive
// deprecate-and-re-add workaround that spawns conflicting "official" entries. A
// deprecated entry is terminal (ErrCannotUpdateDeprecated). When the edited entry is
// published, its two RAG documents are re-indexed so search reflects the change.
func (s *KBService) Update(
	ctx context.Context,
	id string,
	problem string,
	failedApproaches []kb.Approach,
	solution, solutionContext, rationale string,
	tags []string,
) error {
	entry, err := s.repo.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("kbapp: Update get: %w", err)
	}
	if entry.Status == kb.KBDeprecated {
		return kb.ErrCannotUpdateDeprecated
	}
	if err := entry.Update(problem, failedApproaches, solution, solutionContext, rationale, tags); err != nil {
		return fmt.Errorf("kbapp: Update: %w", err)
	}
	if err := s.repo.Update(ctx, entry); err != nil {
		return fmt.Errorf("kbapp: Update repo: %w", err)
	}
	// A published entry has live RAG documents; refresh them (idempotent upsert by
	// docID) so semantic search never serves the pre-edit text.
	if entry.Status == kb.KBPublished {
		if err := s.reindex(ctx, entry); err != nil {
			return fmt.Errorf("kbapp: Update: %w", err)
		}
	}
	return nil
}

// reindex upserts the problem + solution RAG documents for a published entry. The two
// docIDs are stable ("<id>:problem" / "<id>:solution"), so re-indexing overwrites the
// existing vectors in place — shared by Publish and Update.
func (s *KBService) reindex(ctx context.Context, entry kb.KBEntry) error {
	if err := s.rag.Index(ctx, entry.ID+":problem", entry.WorkspaceID, entry.Problem); err != nil {
		return fmt.Errorf("rag-index problem: %w", err)
	}
	if err := s.rag.Index(ctx, entry.ID+":solution", entry.WorkspaceID, solutionRAGText(entry)); err != nil {
		return fmt.Errorf("rag-index solution: %w", err)
	}
	return nil
}

// solutionRAGText composes the solution document indexed for semantic search from the
// solution, its rationale, and its context.
func solutionRAGText(entry kb.KBEntry) string {
	return entry.Solution + " " + entry.Rationale + " " + entry.SolutionContext
}

// ── Read operations ───────────────────────────────────────────────────────────

// Get retrieves a single KBEntry by ID. Returns kb.ErrNotFound when absent.
func (s *KBService) Get(ctx context.Context, id string) (kb.KBEntry, error) {
	entry, err := s.repo.Get(ctx, id)
	if err != nil {
		return kb.KBEntry{}, fmt.Errorf("kbapp: Get: %w", err)
	}
	return entry, nil
}

// List returns entries filtered by workspaceID, optional status, and optional tags.
func (s *KBService) List(ctx context.Context, workspaceID string, status kb.KBStatus, tags []string) ([]kb.KBEntry, error) {
	entries, err := s.repo.List(ctx, workspaceID, status, tags)
	if err != nil {
		return nil, fmt.Errorf("kbapp: List: %w", err)
	}
	return entries, nil
}

// Delete removes RAG documents (best-effort) then deletes the KB entry.
func (s *KBService) Delete(ctx context.Context, id string) error {
	if err := s.rag.Delete(ctx, id+":problem"); err != nil {
		s.logger.Warn("kbapp: Delete failed to remove problem RAG doc", "id", id, "err", err)
	}
	if err := s.rag.Delete(ctx, id+":solution"); err != nil {
		s.logger.Warn("kbapp: Delete failed to remove solution RAG doc", "id", id, "err", err)
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return fmt.Errorf("kbapp: Delete: %w", err)
	}
	return nil
}

// kbServiceSearchOversampleFactor mirrors kbSearchOversampleFactor (same
// rationale) for KBService.Search's own RAG call — this method is currently
// unreachable via the workspace.kb-search HTTP handler (which always
// prefers KBSearchService when GraphSearch is wired, i.e. always in
// production today) but is kept behaviourally consistent as a fallback path.
const kbServiceSearchOversampleFactor = 4

// Search merges full-text search (FTS via repo) and semantic search (RAG) results,
// deduplicates by ID, and returns up to k entries ranked by relevance.
// FTS errors and RAG errors are tolerated (each contributes what it can).
//
// tags optionally scopes results to entries carrying every tag listed
// (CD-KB-SEARCH-TAG-FILTER) — an empty/nil tags leaves behaviour identical to
// before this parameter existed.
func (s *KBService) Search(ctx context.Context, workspaceID, query string, k int, tags []string) ([]kb.KBEntry, error) {
	ftsResults, _ := s.repo.Search(ctx, workspaceID, query)

	ragK := k
	if len(tags) > 0 {
		ragK = k * kbServiceSearchOversampleFactor
	}
	ragIDs, _ := s.rag.Search(ctx, workspaceID, query, ragK)

	// Collect unique entries: FTS first (ranked higher), then RAG hydration.
	seen := make(map[string]struct{}, len(ftsResults)+len(ragIDs))
	results := make([]kb.KBEntry, 0, k)

	for _, e := range ftsResults {
		if len(results) >= k {
			break
		}
		if _, dup := seen[e.ID]; dup {
			continue
		}
		if !hasAllTags(e.Tags, tags) {
			continue
		}
		seen[e.ID] = struct{}{}
		results = append(results, e)
	}

	for _, docID := range ragIDs {
		if len(results) >= k {
			break
		}
		// docID may be "<entryID>:problem" or "<entryID>:solution" — strip suffix.
		entryID := stripRAGSuffix(docID)
		if _, dup := seen[entryID]; dup {
			continue
		}
		entry, err := s.repo.Get(ctx, entryID)
		if err != nil {
			continue // entry may have been deleted; skip gracefully
		}
		if !hasAllTags(entry.Tags, tags) {
			continue
		}
		seen[entryID] = struct{}{}
		results = append(results, entry)
	}

	return results, nil
}

// SessionLoad returns a markdown-formatted snapshot of the top-k published KB
// entries for workspaceID, suitable for injection into an LLM context window.
func (s *KBService) SessionLoad(ctx context.Context, workspaceID string, k int) (string, error) {
	const maxProblem = 120
	const maxSolution = 200

	entries, err := s.repo.List(ctx, workspaceID, kb.KBPublished, nil)
	if err != nil {
		return "", fmt.Errorf("kbapp: SessionLoad list: %w", err)
	}

	if len(entries) > k {
		entries = entries[:k]
	}

	var b strings.Builder
	b.WriteString("## Workspace KB\n")
	for _, e := range entries {
		problem := truncate(e.Problem, maxProblem)
		solution := truncate(e.Solution, maxSolution)
		fmt.Fprintf(&b, "### %s\n**Solution:** %s\n", problem, solution)
	}
	return b.String(), nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

// stripRAGSuffix removes the ":problem" or ":solution" suffix that KBService
// appends when indexing RAG documents, restoring the original entry ID.
func stripRAGSuffix(docID string) string {
	if idx := strings.LastIndex(docID, ":"); idx >= 0 {
		return docID[:idx]
	}
	return docID
}

// truncate shortens s to at most max runes, appending "..." when truncated.
func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "..."
}
