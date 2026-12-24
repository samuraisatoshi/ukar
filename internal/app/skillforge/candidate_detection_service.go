// Package skillforgeapp implements the application-layer use case that
// detects repeatable procedures across published KB entries and tracks them
// as skillforge.SkillCandidate rows (EP-SKILL-AUTOCREATE, CD-SKILLFORGE-DOMAIN-DETECTION).
//
// Layering: internal/domain/skillforge (ports) + internal/domain/kb,
// internal/domain/inference (reused domain ports) → internal/app/skillforge
// (this package) → wired into kbapp.KBService.SetCandidateDetector at the
// composition root. This package MUST NOT import internal/infra.
package skillforgeapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	"github.com/samuraisatoshi/ukar/internal/domain/skillforge"
)

// candidateSearchK bounds the number of embedding hits judged per publish —
// an explicit cap (per CD-SKILLFORGE-DOMAIN-DETECTION) that keeps a large KB
// from triggering an unbounded fan-out of LLM judgment calls on every publish.
const candidateSearchK = 3

// adhocScopeTag scopes detection to same-domain comparisons for entries
// tagged "adhoc" (ad-hoc scripts/pipelines): an ad-hoc problem is only ever
// judged against other ad-hoc problems, never against unrelated KB domains
// (design-decision, bug-resolved, ...) that happen to embed close by pure
// text coincidence (CD-SKILLFORGE-DETECTION-TAG-SCOPE). Entries without this
// tag keep the original untagged, unscoped behavior unchanged.
const adhocScopeTag = "adhoc"

// adhocOversampleFactor widens the initial embedding search for "adhoc"
// entries so that filtering out-of-scope hits still leaves candidateSearchK
// judgment slots to fill — without oversampling, the unfiltered top-K nearest
// neighbors could be entirely non-adhoc, starving a true adhoc duplicate
// ranked lower purely because it shares less surface vocabulary.
const adhocOversampleFactor = 4

// sameProcedureMinConfidence is the LLM judgment confidence threshold above
// which a hit is treated as a confirmed repeated procedure. Below this, the
// embedding hit alone never creates or grows a candidate (avoids false
// positives from the cheap first-stage filter alone).
const sameProcedureMinConfidence = 0.8

// SimilaritySearcher is the narrow port CandidateDetectionService needs to
// find KB documents similar to a query — satisfied structurally by the same
// kbapp.RAGIndexer instance already injected into KBService, reused rather
// than reimplemented. The returned IDs may carry a ":problem"/":solution"
// suffix (see stripDocSuffix).
type SimilaritySearcher interface {
	Search(ctx context.Context, workspaceID, query string, k int) ([]string, error)
}

// EntryReader is the narrow port needed to hydrate a KBEntry's Problem text
// given its ID for LLM judgment — satisfied structurally by kbapp.KBService.Get
// or the underlying kb.KBRepository.
type EntryReader interface {
	Get(ctx context.Context, id string) (kb.KBEntry, error)
}

// NoteAdder is the narrow port used to surface a freshly-created candidate to
// human reviewers as a discovery note — satisfied structurally by
// ctxapp.NoteService.AddNote. Optional (nil-safe via SetNoteAdder): when
// unset, announceReady simply skips the note (the staging file write still
// happens).
type NoteAdder interface {
	AddNote(ctx context.Context, workspaceID, sessionID, content string, noteType ctxdomain.NoteType, tags []string) (ctxdomain.Note, error)
}

// samePatternJudgment is the JSON shape requested from inference.LocalInference.
type samePatternJudgment struct {
	SamePattern bool    `json:"same_pattern"`
	Confidence  float64 `json:"confidence"`
}

// CandidateDetectionService implements kbapp.CandidateDetector (structurally
// — this package never imports kbapp, avoiding an import cycle) via a
// two-stage filter: a cheap embedding search (SimilaritySearcher) narrows
// candidates to the top candidateSearchK hits, then an LLM judgment call
// (inference.LocalInference) confirms whether the two problems describe the
// same repeatable procedure. Detection is best-effort by design — Detect
// never returns an error, it logs and continues, so it can never abort the
// caller's kbapp.KBService.Publish flow.
type CandidateDetectionService struct {
	search   SimilaritySearcher
	reader   EntryReader
	llm      inference.LocalInference
	store    skillforge.Store
	notes    NoteAdder // optional; nil = no discovery note (see SetNoteAdder)
	repoRoot string
	logger   *slog.Logger
}

// NewCandidateDetectionService wires a service. search/reader/llm/store are
// required; logger may be nil (a default slog logger is used in that case).
// notes starts nil (disabled) — see SetNoteAdder. repoRoot is resolved once
// via resolveRepoRoot (REPO_ROOT env, falling back to cwd) for the staging
// write in announceReady.
func NewCandidateDetectionService(
	search SimilaritySearcher,
	reader EntryReader,
	llm inference.LocalInference,
	store skillforge.Store,
	logger *slog.Logger,
) *CandidateDetectionService {
	if logger == nil {
		logger = slog.Default()
	}
	return &CandidateDetectionService{search: search, reader: reader, llm: llm, store: store, logger: logger, repoRoot: resolveRepoRoot()}
}

// SetRepoRoot overrides the resolved repo root (see NewCandidateDetectionService)
// — primarily for tests, which must never let announceReady's staging write
// land inside the real repo tree (resolveRepoRoot's cwd fallback resolves to
// the test binary's working directory, i.e. this package's source directory).
func (s *CandidateDetectionService) SetRepoRoot(root string) { s.repoRoot = root }

// SetNoteAdder wires the optional discovery-note hook (CD-SKILLFORGE-PROMOTION-MCP).
// nil (the default) simply disables the note — the staging file write in
// announceReady is the load-bearing "ready for review" signal; the note is a
// convenience surfaced on top of it.
func (s *CandidateDetectionService) SetNoteAdder(na NoteAdder) { s.notes = na }

// Detect searches for previously published KB entries similar to entry.Problem,
// and for each of the top candidateSearchK hits asks inference.LocalInference
// whether the two problems describe the same repeatable procedure. A
// confirmed hit creates or grows a SkillCandidate (see recordConfirmedMatch).
//
// Detect ALWAYS returns nil: every failure mode (embedding search error, LLM
// error, malformed JSON, store error) is logged via slog and skipped so a
// transient detection failure never blocks kbapp.KBService.Publish, which
// must always succeed regardless of detection outcome.
func (s *CandidateDetectionService) Detect(ctx context.Context, entry kb.KBEntry) error {
	scoped := containsString(entry.Tags, adhocScopeTag)
	k := candidateSearchK
	if scoped {
		k = candidateSearchK * adhocOversampleFactor
	}

	hits, err := s.search.Search(ctx, entry.WorkspaceID, entry.Problem, k)
	if err != nil {
		s.logger.Warn("skillforge: candidate search failed", "kb_id", entry.ID, "err", err)
		return nil
	}

	judged := 0
	for _, hit := range hits {
		if judged >= candidateSearchK {
			break
		}
		if s.judgeAndRecord(ctx, entry, hit, scoped) {
			judged++
		}
	}
	return nil
}

// judgeAndRecord hydrates one embedding hit (`older`, a previously published
// entry), asks the LLM whether it describes the same procedure as entry
// (`newer`), and on confirmation delegates to recordConfirmedMatch. All
// errors are logged and swallowed (see Detect). Returns true iff an LLM
// judgment call was actually spent on this hit — false for a self-match or an
// out-of-scope hit (scoped=true and older lacks adhocScopeTag), neither of
// which should count against Detect's candidateSearchK judgment budget.
func (s *CandidateDetectionService) judgeAndRecord(ctx context.Context, newer kb.KBEntry, hit string, scoped bool) bool {
	olderID := stripDocSuffix(hit)
	if olderID == "" || olderID == newer.ID {
		return false // self-match guard: never compare an entry to itself
	}

	older, err := s.reader.Get(ctx, olderID)
	if err != nil {
		s.logger.Warn("skillforge: candidate hydrate failed", "kb_id", newer.ID, "hit_id", olderID, "err", err)
		return false
	}

	if scoped && !containsString(older.Tags, adhocScopeTag) {
		return false // out of scope: never spend a judgment slot comparing across unrelated KB domains
	}

	confirmed, confidence, err := s.judgeSamePattern(ctx, newer.Problem, older.Problem)
	if err != nil {
		s.logger.Warn("skillforge: candidate judgment failed", "kb_id", newer.ID, "hit_id", olderID, "err", err)
		return true
	}
	if !confirmed {
		return true
	}

	s.recordConfirmedMatch(ctx, older, newer, confidence)
	return true
}

// recordConfirmedMatch persists the confirmation that `older` (a previously
// published KBEntry the embedding search matched) and `newer` (the entry that
// just triggered detection) describe the same repeatable procedure.
//
// The candidate's identity is anchored on `older`, NOT on whichever entry
// happened to trigger this detection: TriggerPhrase/hash are derived from
// older.Problem, and the existing-candidate lookup goes through
// FindCandidateByKBEntryID(older.ID) — never by re-hashing newer.Problem.
// This is deliberate: hashing the newest entry's text on every detection
// would produce a fresh key each time (every publish has different Problem
// text), so ReuseCount could never accumulate past 1 even when the same
// procedure keeps recurring. Anchoring on the historical member instead lets
// a 3rd, 4th, ... occurrence — matched against EITHER the original entry or
// any later member already recorded in SourceKBIDs — resolve back to the
// SAME candidate row via FindCandidateByKBEntryID.
func (s *CandidateDetectionService) recordConfirmedMatch(ctx context.Context, older, newer kb.KBEntry, confidence float64) {
	existing, err := s.store.FindCandidateByKBEntryID(ctx, older.ID)
	if err == nil {
		s.incrementExisting(ctx, existing, newer, confidence)
		return
	}
	if !errors.Is(err, skillforge.ErrCandidateNotFound) {
		s.logger.Warn("skillforge: candidate lookup failed", "kb_id", newer.ID, "hit_id", older.ID, "err", err)
		return
	}

	// No candidate tracks `older` yet: this is the first confirmed repetition
	// of the procedure, so the new candidate already represents TWO occurrences
	// (older + newer) — ReuseCount starts at 2, never 1.
	candidate, err := skillforge.NewSkillCandidate(
		candidateTitle(older.Problem), older.Solution, older.Problem, 2,
		[]string{older.ID, newer.ID}, sourceCardIDs(older, newer),
	)
	if err != nil {
		s.logger.Warn("skillforge: candidate construction failed", "kb_id", newer.ID, "hit_id", older.ID, "err", err)
		return
	}

	if err := s.store.CreateCandidate(ctx, candidate); err != nil {
		if errors.Is(err, skillforge.ErrCandidateAlreadyExists) {
			// Lost a race against a concurrent detection anchored on the same
			// `older` entry — recover by incrementing the row it just created
			// instead of silently dropping this confirmed match.
			again, getErr := s.store.GetCandidateByHash(ctx, candidate.TriggerPhraseHash)
			if getErr != nil {
				s.logger.Warn("skillforge: candidate race-recovery lookup failed", "kb_id", newer.ID, "hit_id", older.ID, "err", getErr)
				return
			}
			s.incrementExisting(ctx, again, newer, confidence)
			return
		}
		s.logger.Warn("skillforge: candidate create failed", "kb_id", newer.ID, "hit_id", older.ID, "err", err)
		return
	}
	s.logger.Info("skillforge: candidate detected", "kb_id", newer.ID, "hit_id", older.ID, "confidence", confidence, "reuse_count", candidate.ReuseCount)
	s.announceReady(ctx, candidate, newer)
}

// incrementExisting bumps an already-tracked candidate when newer is
// confirmed to be another occurrence of the same procedure. A no-op when
// newer.ID is already recorded (idempotent — guards a re-run/retry from
// double-counting the same publish).
func (s *CandidateDetectionService) incrementExisting(ctx context.Context, existing skillforge.SkillCandidate, newer kb.KBEntry, confidence float64) {
	if containsString(existing.SourceKBIDs, newer.ID) {
		return
	}
	if err := s.store.IncrementCandidate(ctx, existing.ID, newer.ID, newer.CardID); err != nil {
		s.logger.Warn("skillforge: candidate increment failed", "candidate_id", existing.ID, "kb_id", newer.ID, "err", err)
		return
	}
	s.logger.Info("skillforge: candidate reuse confirmed", "candidate_id", existing.ID, "kb_id", newer.ID, "confidence", confidence, "reuse_count", existing.ReuseCount+1)
}

// judgeSamePattern asks inference.LocalInference whether problemA and problemB
// describe the same repeatable procedure, requesting a strict JSON reply.
// Returns confirmed=true only when the model reports same_pattern=true AND
// confidence>=sameProcedureMinConfidence — an embedding hit alone is never
// enough (that would defeat the second stage's purpose of avoiding false
// positives from semantically-close-but-different problems).
func (s *CandidateDetectionService) judgeSamePattern(ctx context.Context, problemA, problemB string) (bool, float64, error) {
	prompt := fmt.Sprintf(`Do these two problem descriptions describe the SAME repeatable procedure (i.e. would the same fix/steps solve both)?

Problem A: %s

Problem B: %s

Respond with ONLY a JSON object, no prose, no markdown fences: {"same_pattern": <bool>, "confidence": <float 0.0-1.0>}`, problemA, problemB)

	raw, err := s.llm.Complete(ctx, inference.CompletionRequest{Prompt: prompt})
	if err != nil {
		return false, 0, fmt.Errorf("skillforge: llm judgment: %w", err)
	}

	var judgment samePatternJudgment
	if err := json.Unmarshal([]byte(extractJSONObject(raw)), &judgment); err != nil {
		return false, 0, fmt.Errorf("skillforge: parse llm judgment %q: %w", raw, err)
	}
	return judgment.SamePattern && judgment.Confidence >= sameProcedureMinConfidence, judgment.Confidence, nil
}

// ── helpers ───────────────────────────────────────────────────────────────

// stripDocSuffix removes the ":problem"/":solution" suffix kbapp.KBService
// appends to RAG document IDs, restoring the original KBEntry ID.
func stripDocSuffix(docID string) string {
	if idx := strings.LastIndex(docID, ":"); idx >= 0 {
		return docID[:idx]
	}
	return docID
}

// candidateTitle derives a short SkillCandidate title from a KBEntry problem
// statement, truncating so it stays a title rather than a paragraph.
func candidateTitle(problem string) string {
	const maxTitle = 80
	runes := []rune(strings.TrimSpace(problem))
	if len(runes) <= maxTitle {
		return string(runes)
	}
	return string(runes[:maxTitle]) + "..."
}

// sourceCardIDs collects the non-empty CardIDs of the two KBEntries involved
// in a newly-created candidate, in stable order.
func sourceCardIDs(older, newer kb.KBEntry) []string {
	ids := make([]string, 0, 2)
	if older.CardID != "" {
		ids = append(ids, older.CardID)
	}
	if newer.CardID != "" {
		ids = append(ids, newer.CardID)
	}
	return ids
}

// containsString reports whether target is present in list.
func containsString(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}

// extractJSONObject trims markdown code fences and surrounding prose a local
// model sometimes wraps its JSON reply in, returning the substring from the
// first '{' to the last '}'. Returns raw unchanged if no braces are found (the
// subsequent json.Unmarshal then fails with a clear error).
func extractJSONObject(raw string) string {
	start := strings.IndexByte(raw, '{')
	end := strings.LastIndexByte(raw, '}')
	if start < 0 || end < 0 || end < start {
		return raw
	}
	return raw[start : end+1]
}

// announceReady is called exactly once, at the moment a SkillCandidate is
// first created (ReuseCount reaches 2) — the "ready for human review" signal
// per CD-SKILLFORGE-PROMOTION-MCP. It writes a STAGING copy of BodyTemplate
// to .ukar/commands/candidates/<slug>.md (deliberately NOT one of the live
// command paths — see PromotionService, the only place those are written)
// and emits a NoteTypeDiscovery context note when a NoteAdder is wired. Both
// are pure UI convenience: PromotionService.Promote always re-reads the
// candidate from Store rather than trusting either of them. Failures here are
// logged and swallowed, same as every other Detect side-effect.
func (s *CandidateDetectionService) announceReady(ctx context.Context, candidate skillforge.SkillCandidate, newer kb.KBEntry) {
	slug := Slugify(candidate.Title)
	stagingPath := filepath.Join(s.repoRoot, ".ukar/commands/candidates", slug+".md")
	if err := writeFileEnsureDir(stagingPath, candidate.BodyTemplate); err != nil {
		s.logger.Warn("skillforge: staging write failed", "candidate_id", candidate.ID, "path", stagingPath, "err", err)
	}

	if s.notes == nil {
		return
	}
	content := fmt.Sprintf(
		"Skill candidate ready for review: %q (reuse_count=%d). Staged at %s. Promote via skillforge_candidate-promote(candidate_id=%q, by_human=true) after review, or reject via skillforge_candidate-reject.",
		candidate.Title, candidate.ReuseCount, stagingPath, candidate.ID,
	)
	if _, err := s.notes.AddNote(ctx, newer.WorkspaceID, newer.SessionID, content, ctxdomain.NoteTypeDiscovery, []string{"skillforge", "candidate-ready"}); err != nil {
		s.logger.Warn("skillforge: discovery note failed", "candidate_id", candidate.ID, "err", err)
	}
}
