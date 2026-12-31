package context

import (
	"context"
	"fmt"
	"strings"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
)

// DomainKnowledgeProvider supplies compact ontology bullets for post-compaction resume.
type DomainKnowledgeProvider interface {
	BriefLines(ctx context.Context, workspaceID, target string, maxLines int) []string
}

// FailedAttemptService records failed attempts, detects loops, and builds compact resume packets.
type FailedAttemptService struct {
	attempts    ctxdomain.FailedAttemptRepository
	sessions    ctxdomain.SessionRepository
	checkpoints ctxdomain.CheckpointRepository
	notes       ctxdomain.NoteRepository
	knowledge         DomainKnowledgeProvider
	episodicKnowledge DomainKnowledgeProvider
	onRecord          func(context.Context, ctxdomain.AttemptRecordResult)
}

// WithEpisodicKnowledge attaches an optional episodic memory provider for compact resume packets.
func (s *FailedAttemptService) WithEpisodicKnowledge(p DomainKnowledgeProvider) *FailedAttemptService {
	s.episodicKnowledge = p
	return s
}

// WithDomainKnowledge attaches an optional ontology knowledge provider for compact resume packets.
func (s *FailedAttemptService) WithDomainKnowledge(p DomainKnowledgeProvider) *FailedAttemptService {
	s.knowledge = p
	return s
}

// WithOnRecord attaches an optional post-save hook invoked after RecordFailedAttempt persists.
func (s *FailedAttemptService) WithOnRecord(fn func(context.Context, ctxdomain.AttemptRecordResult)) *FailedAttemptService {
	s.onRecord = fn
	return s
}

// NewFailedAttemptService constructs a FailedAttemptService with its required repositories.
func NewFailedAttemptService(
	attempts ctxdomain.FailedAttemptRepository,
	sessions ctxdomain.SessionRepository,
	checkpoints ctxdomain.CheckpointRepository,
	notes ctxdomain.NoteRepository,
) *FailedAttemptService {
	return &FailedAttemptService{
		attempts:    attempts,
		sessions:    sessions,
		checkpoints: checkpoints,
		notes:       notes,
	}
}

// RecordFailedAttemptInput holds fields required to log one failed attempt.
type RecordFailedAttemptInput struct {
	WorkspaceID  string
	SessionID    string
	CardID       string
	TaskID       string
	Approach     string
	ErrorSummary string
	PremiseID    string
}

// RecordFailedAttempt persists a failed attempt and reports whether a failure loop occurred.
func (s *FailedAttemptService) RecordFailedAttempt(ctx context.Context, in RecordFailedAttemptInput) (ctxdomain.AttemptRecordResult, error) {
	attempt, err := ctxdomain.NewFailedAttempt(
		in.WorkspaceID, in.SessionID, in.CardID, in.TaskID,
		in.Approach, in.ErrorSummary, in.PremiseID,
	)
	if err != nil {
		return ctxdomain.AttemptRecordResult{}, err
	}
	if err := s.attempts.Save(ctx, attempt); err != nil {
		return ctxdomain.AttemptRecordResult{}, fmt.Errorf("failed_attempt_service: save: %w", err)
	}
	count, err := s.attempts.CountByFingerprint(ctx, attempt.WorkspaceID, attempt.CardID, attempt.SessionID, attempt.ErrorFingerprint)
	if err != nil {
		return ctxdomain.AttemptRecordResult{}, fmt.Errorf("failed_attempt_service: count: %w", err)
	}
	loopDetected := count >= ctxdomain.LoopDetectionThreshold
	res := ctxdomain.AttemptRecordResult{
		Attempt:      attempt,
		RepeatCount:  count,
		LoopDetected: loopDetected,
	}
	if loopDetected {
		res.Warning = fmt.Sprintf(
			"Loop detected: identical failure recorded %d times (fingerprint %s). Stop this approach and select a different strategy.",
			count, attempt.ErrorFingerprint,
		)
	}
	if s.onRecord != nil {
		s.onRecord(ctx, res)
	}
	return res, nil
}

// CompactResumeInput specifies the scope and token limit for a compact resume packet.
type CompactResumeInput struct {
	WorkspaceID string
	SessionID   string
	CardID      string
	TaskID      string
	MaxTokens   int
}

// BuildCompactResume gathers bounded session state and failed attempts into a compact resume packet.
func (s *FailedAttemptService) BuildCompactResume(ctx context.Context, in CompactResumeInput) (ctxdomain.CompactResumePacket, error) {
	ws := strings.TrimSpace(in.WorkspaceID)
	if ws == "" {
		return ctxdomain.CompactResumePacket{}, fmt.Errorf("failed_attempt_service: workspace_id is required")
	}

	var sess *ctxdomain.Session
	sid := strings.TrimSpace(in.SessionID)
	if sid != "" {
		found, err := s.sessions.FindByID(ctx, sid)
		if err != nil {
			return ctxdomain.CompactResumePacket{}, fmt.Errorf("failed_attempt_service: find session: %w", err)
		}
		if found.WorkspaceID != ws {
			return ctxdomain.CompactResumePacket{}, ctxdomain.ErrSessionNotFound
		}
		sess = &found
	} else {
		active, err := s.sessions.FindActive(ctx, ws)
		if err != nil {
			return ctxdomain.CompactResumePacket{}, fmt.Errorf("failed_attempt_service: find active session: %w", err)
		}
		sess = active
	}

	var (
		resolvedSessionID string
		checkpoints       []ctxdomain.Checkpoint
	)
	if sess != nil {
		resolvedSessionID = sess.ID
		var err error
		checkpoints, err = s.checkpoints.ListBySession(ctx, sess.ID)
		if err != nil {
			return ctxdomain.CompactResumePacket{}, fmt.Errorf("failed_attempt_service: list checkpoints: %w", err)
		}
	}

	allNotes, err := s.notes.Search(ctx, ws, "", ctxdomain.SearchOpts{})
	if err != nil {
		return ctxdomain.CompactResumePacket{}, fmt.Errorf("failed_attempt_service: search notes: %w", err)
	}
	filteredNotes := make([]ctxdomain.Note, 0, len(allNotes))
	for _, n := range allNotes {
		if sess != nil {
			if n.SessionID == sess.ID {
				filteredNotes = append(filteredNotes, n)
			}
			continue
		}
		if n.Type == ctxdomain.NoteTypeDecision || n.Type == ctxdomain.NoteTypeBlocker {
			filteredNotes = append(filteredNotes, n)
		}
	}

	attempts, err := s.attempts.ListRecent(ctx, ws, ctxdomain.FailedAttemptFilter{
		SessionID: resolvedSessionID,
		CardID:    strings.TrimSpace(in.CardID),
		TaskID:    strings.TrimSpace(in.TaskID),
		Limit:     20,
	})
	if err != nil {
		return ctxdomain.CompactResumePacket{}, fmt.Errorf("failed_attempt_service: list failed attempts: %w", err)
	}

	pkt := ctxdomain.BuildCompactResume(ws, in.CardID, in.TaskID, sess, checkpoints, filteredNotes, attempts, in.MaxTokens)
	if s.knowledge != nil {
		lines := s.knowledge.BriefLines(ctx, ws, strings.TrimSpace(in.CardID), 4)
		if len(lines) > 0 {
			pkt.DomainKnowledge = append(pkt.DomainKnowledge, lines...)
		}
	}
	if s.episodicKnowledge != nil {
		lines := s.episodicKnowledge.BriefLines(ctx, ws, strings.TrimSpace(in.CardID), 2)
		if len(lines) > 0 {
			pkt.DomainKnowledge = append(pkt.DomainKnowledge, lines...)
		}
	}
	if len(pkt.DomainKnowledge) > 0 {
		pkt = ctxdomain.ApplyCompactResumeBudget(pkt)
	}
	return pkt, nil
}
