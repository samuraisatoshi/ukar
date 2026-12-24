package runbookforgeapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/runbookforge"
)

const (
	// similaritySearchK bounds the embedding hits judged per first sighting — an
	// explicit cap so a large observation corpus never fans out into unbounded
	// LLM judgment calls.
	similaritySearchK = 5
	// sameOpMinConfidence is the LLM confidence floor for treating two op
	// skeletons as the same repeatable operation.
	sameOpMinConfidence = 0.8
)

// NoteAdder is the narrow port used to surface a freshly-created candidate to
// human reviewers as a discovery note — satisfied structurally by
// ctxapp.NoteService.AddNote. Optional (nil-safe via SetNoteAdder).
type NoteAdder interface {
	AddNote(ctx context.Context, workspaceID, sessionID, content string, noteType ctxdomain.NoteType, tags []string) (ctxdomain.Note, error)
}

// sameOpJudgment is the JSON shape requested from inference.LocalInference.
type sameOpJudgment struct {
	SameOp     bool    `json:"same_op"`
	Confidence float64 `json:"confidence"`
}

// CandidateDetectionService detects repeated ad-hoc ops and tracks them as
// RunbookCandidate rows via a two-stage filter: a cheap exact op-signature hash
// (ObservationStore, no model call) catches the dominant case of an identical
// re-run, and an optional embedding search + LLM judgment (both nil-safe) merges
// a lexically-different-but-equivalent repeat into an existing candidate. The
// hot-path entry Observe is best-effort — every failure is logged and swallowed
// so detection can never affect the bash caller.
type CandidateDetectionService struct {
	observations runbookforge.ObservationStore
	candidates   runbookforge.Store
	embedder     inference.Embedder       // optional; nil => exact-hash-only
	llm          inference.LocalInference // optional; nil => no fuzzy judge
	notes        NoteAdder                // optional; nil => no discovery note
	logger       *slog.Logger
}

// NewCandidateDetectionService wires a service. observations/candidates are
// required; logger may be nil (a default slog logger is used). The embedder, LLM
// and NoteAdder start disabled — see the Set* methods.
func NewCandidateDetectionService(observations runbookforge.ObservationStore, candidates runbookforge.Store, logger *slog.Logger) *CandidateDetectionService {
	if logger == nil {
		logger = slog.Default()
	}
	return &CandidateDetectionService{observations: observations, candidates: candidates, logger: logger}
}

// SetEmbedder enables the first stage of fuzzy matching (nil-safe default off).
func (s *CandidateDetectionService) SetEmbedder(e inference.Embedder) { s.embedder = e }

// SetLLM enables the second stage of fuzzy matching (nil-safe default off).
func (s *CandidateDetectionService) SetLLM(l inference.LocalInference) { s.llm = l }

// SetNoteAdder enables the optional discovery note (nil-safe default off).
func (s *CandidateDetectionService) SetNoteAdder(n NoteAdder) { s.notes = n }

// Observe is the fire-and-forget hot-path entry called from the bash audit hook
// after a successful shell execution. occurrenceID is a per-execution identity
// (the PTY output file path) that makes re-detection of the SAME execution
// idempotent. It never returns an error: a transient detection failure must not
// affect the command that triggered it.
func (s *CandidateDetectionService) Observe(ctx context.Context, workspaceID, occurrenceID, rawCommand string) {
	if strings.TrimSpace(workspaceID) == "" || strings.TrimSpace(rawCommand) == "" {
		return
	}
	if !IsSubstantialInlineOp(rawCommand) {
		return // eligibility gate: ignore routine commands (git status, ls, go test, ...)
	}
	skeleton := Normalize(rawCommand)
	if skeleton == "" {
		return
	}
	sample := sampleFromSkeleton(skeleton)

	var embedding []float32
	if s.embedder != nil {
		if v, err := s.embedder.Embed(ctx, skeleton); err != nil {
			s.logger.Warn("runbookforge: embed failed", "err", err)
		} else {
			embedding = v
		}
	}

	obs, err := runbookforge.NewObservation(workspaceID, skeleton, sample, occurrenceID, embedding)
	if err != nil {
		s.logger.Warn("runbookforge: observation construction failed", "err", err)
		return
	}

	isNew, stored, err := s.observations.UpsertSighting(ctx, obs)
	if err != nil {
		s.logger.Warn("runbookforge: upsert sighting failed", "err", err)
		return
	}

	if isNew {
		// First sighting of this exact signature is now remembered; only a wired
		// fuzzy stage can promote it immediately (by merging into an equivalent
		// existing candidate). Otherwise nothing is created — a single occurrence
		// never yields a candidate.
		s.tryFuzzyMerge(ctx, stored, occurrenceID, sample)
		return
	}

	// Exact-signature repeat.
	if stored.CandidateID != "" {
		s.incrementExisting(ctx, stored.CandidateID, occurrenceID, sample)
		return
	}
	s.createFromSecondSighting(ctx, stored, occurrenceID, sample)
}

// createFromSecondSighting turns a signature seen exactly twice into a new
// candidate (ReuseCount starts at 2: the remembered first sighting plus this
// repeat) and links the observation row to it as the alias index.
func (s *CandidateDetectionService) createFromSecondSighting(ctx context.Context, obs runbookforge.Observation, occurrenceID, sample string) {
	if occurrenceID != "" && occurrenceID == obs.FirstOccurrenceID {
		return // same execution re-observed (e.g. a retry): not a real repeat, never create from one occurrence
	}
	candidate, err := runbookforge.NewRunbookCandidate(
		obs.WorkspaceID, candidateTitle(obs.OpSkeleton), obs.OpSkeleton, sample, 2,
		[]string{obs.FirstOccurrenceID, occurrenceID},
	)
	if err != nil {
		s.logger.Warn("runbookforge: candidate construction failed", "err", err)
		return
	}
	if err := s.candidates.CreateCandidate(ctx, candidate); err != nil {
		if errors.Is(err, runbookforge.ErrCandidateAlreadyExists) {
			// Lost a race against a concurrent detection on the same signature —
			// recover by incrementing the row it just created.
			again, getErr := s.candidates.GetCandidateByHash(ctx, obs.WorkspaceID, obs.OpSignatureHash)
			if getErr != nil {
				s.logger.Warn("runbookforge: candidate race-recovery lookup failed", "err", getErr)
				return
			}
			s.incrementExisting(ctx, again.ID, occurrenceID, sample)
			return
		}
		s.logger.Warn("runbookforge: candidate create failed", "err", err)
		return
	}
	if err := s.observations.LinkCandidate(ctx, obs.WorkspaceID, obs.OpSignatureHash, candidate.ID); err != nil {
		s.logger.Warn("runbookforge: link candidate failed", "candidate_id", candidate.ID, "err", err)
	}
	s.logger.Info("runbookforge: candidate detected", "candidate_id", candidate.ID, "reuse_count", candidate.ReuseCount)
	s.announceReady(ctx, candidate)
}

// incrementExisting bumps an already-tracked candidate for another occurrence.
// Idempotent on occurrenceID at the store layer.
func (s *CandidateDetectionService) incrementExisting(ctx context.Context, candidateID, occurrenceID, sample string) {
	if err := s.candidates.IncrementCandidate(ctx, candidateID, occurrenceID, sample); err != nil {
		if errors.Is(err, runbookforge.ErrCandidateNotFound) {
			s.logger.Warn("runbookforge: increment target missing", "candidate_id", candidateID)
			return
		}
		s.logger.Warn("runbookforge: candidate increment failed", "candidate_id", candidateID, "err", err)
		return
	}
	s.logger.Info("runbookforge: candidate reuse confirmed", "candidate_id", candidateID)
}

// tryFuzzyMerge is the embedding+LLM second stage. It runs only on a first-ever
// sighting and only when an embedder AND an LLM judge are wired and the
// observation carries an embedding. It merges a semantically-equivalent new
// signature into an EXISTING candidate (increment + alias link); it never
// creates a candidate from two fuzzy first-sightings, so an LLM false positive
// can only grow an already-confirmed candidate, never spawn one.
func (s *CandidateDetectionService) tryFuzzyMerge(ctx context.Context, obs runbookforge.Observation, occurrenceID, sample string) {
	if s.embedder == nil || s.llm == nil || len(obs.Embedding) == 0 {
		return
	}
	hits, err := s.observations.SearchSimilar(ctx, obs.WorkspaceID, obs.Embedding, similaritySearchK)
	if err != nil {
		s.logger.Warn("runbookforge: similarity search failed", "err", err)
		return
	}
	for _, hit := range hits {
		if hit.OpSignatureHash == obs.OpSignatureHash || hit.CandidateID == "" {
			continue // skip self and prior sightings that never became candidates
		}
		same, err := s.judgeSameOp(ctx, obs.OpSkeleton, hit.OpSkeleton)
		if err != nil {
			s.logger.Warn("runbookforge: op judgment failed", "err", err)
			continue
		}
		if !same {
			continue
		}
		s.incrementExisting(ctx, hit.CandidateID, occurrenceID, sample)
		if err := s.observations.LinkCandidate(ctx, obs.WorkspaceID, obs.OpSignatureHash, hit.CandidateID); err != nil {
			s.logger.Warn("runbookforge: alias link failed", "err", err)
		}
		return // first confirmed match wins
	}
}

// judgeSameOp asks the LLM whether two op skeletons are the same repeatable
// operation. Only the normalized, secret-free skeletons are sent — never the raw
// command (the model backend is cloud-routed).
func (s *CandidateDetectionService) judgeSameOp(ctx context.Context, skeletonA, skeletonB string) (bool, error) {
	prompt := fmt.Sprintf(`Do these two shell operation skeletons describe the SAME repeatable operation (would one reusable runbook cover both)?

Op A: %s

Op B: %s

Respond with ONLY a JSON object, no prose, no markdown fences: {"same_op": <bool>, "confidence": <float 0.0-1.0>}`, skeletonA, skeletonB)
	raw, err := s.llm.Complete(ctx, inference.CompletionRequest{Prompt: prompt})
	if err != nil {
		return false, fmt.Errorf("runbookforge: llm judgment: %w", err)
	}
	var j sameOpJudgment
	if err := json.Unmarshal([]byte(extractJSONObject(raw)), &j); err != nil {
		return false, fmt.Errorf("runbookforge: parse llm judgment %q: %w", raw, err)
	}
	return j.SameOp && j.Confidence >= sameOpMinConfidence, nil
}

// announceReady emits a discovery note when a NoteAdder is wired. The note is
// pure convenience — the persisted candidate is the load-bearing signal; the
// promotion service always re-reads it from the store.
func (s *CandidateDetectionService) announceReady(ctx context.Context, c runbookforge.RunbookCandidate) {
	if s.notes == nil {
		return
	}
	content := fmt.Sprintf(
		"Runbook candidate ready for review: %q (reuse_count=%d). Op: %s. Promote via runbookforge_candidate-promote(candidate_id=%q, by_human=true) after review, or reject via runbookforge_candidate-reject.",
		c.Title, c.ReuseCount, c.SampleMasked, c.ID,
	)
	if _, err := s.notes.AddNote(ctx, c.WorkspaceID, "", content, ctxdomain.NoteTypeDiscovery, []string{"runbookforge", "candidate-ready"}); err != nil {
		s.logger.Warn("runbookforge: discovery note failed", "candidate_id", c.ID, "err", err)
	}
}

// ── helpers ───────────────────────────────────────────────────────────────

// candidateTitle derives a short title from an op skeleton.
func candidateTitle(skeleton string) string {
	const maxTitle = 72
	t := strings.TrimSpace(skeleton)
	if t == "" {
		return "ad-hoc op"
	}
	r := []rune(t)
	if len(r) > maxTitle {
		t = string(r[:maxTitle]) + "..."
	}
	return "Ad-hoc op: " + t
}

// extractJSONObject trims markdown fences and prose a local model may wrap its
// reply in, returning the substring from the first '{' to the last '}'.
func extractJSONObject(raw string) string {
	start := strings.IndexByte(raw, '{')
	end := strings.LastIndexByte(raw, '}')
	if start < 0 || end < 0 || end < start {
		return raw
	}
	return raw[start : end+1]
}
