package sessionqa

import (
	"context"
	"fmt"
	"time"
)

// AskCmd is the input for asking a new question.
type AskCmd struct {
	Channel     string
	Slug        string
	Question    string
	TargetAgent string
	AskedBy     string
	FileRefs    []string
}

// AnswerCmd is the input for answering a question.
type AnswerCmd struct {
	Channel    string
	EntryID    string
	Answer     string
	AnsweredBy string
	FileRefs   []string
}

// DecideCmd is the input for recording a binding decision.
type DecideCmd struct {
	Channel   string
	EntryID   string
	Decision  string
	DecidedBy string
	FileRefs  []string
}

// ListCmd filters the list query.
type ListCmd struct {
	Channel string
	Status  string // empty = all
}

// StatusCmd identifies a single Q&A entry.
type StatusCmd struct {
	Channel string
	EntryID string
}

// UseCases is the session-qa application facade.
type UseCases struct {
	repo  QARepository
	clock func() time.Time
}

// NewUseCases constructs the use-cases with a real clock.
func NewUseCases(repo QARepository) *UseCases {
	return &UseCases{repo: repo, clock: time.Now}
}

// Ask creates a new Q&A entry in the channel.
func (uc *UseCases) Ask(ctx context.Context, cmd AskCmd) (QAItem, error) {
	if cmd.Channel == "" {
		return QAItem{}, fmt.Errorf("sessionqa: channel is required")
	}
	if cmd.Slug == "" {
		return QAItem{}, fmt.Errorf("sessionqa: slug is required")
	}
	if len(cmd.Question) == 0 || len(cmd.Question) > 500 {
		return QAItem{}, fmt.Errorf("sessionqa: question must be 1-500 characters")
	}
	if cmd.TargetAgent == "" {
		return QAItem{}, fmt.Errorf("sessionqa: target_agent is required")
	}
	if cmd.AskedBy == "" {
		return QAItem{}, fmt.Errorf("sessionqa: asked_by is required")
	}
	count, err := uc.repo.CountByChannel(ctx, cmd.Channel)
	if err != nil {
		return QAItem{}, err
	}
	now := uc.clock()
	fileRefs := cmd.FileRefs
	if fileRefs == nil {
		fileRefs = []string{}
	}
	item := QAItem{
		Channel:     cmd.Channel,
		EntryID:     fmt.Sprintf("Q%03d-%s", count+1, cmd.Slug),
		Question:    cmd.Question,
		Status:      "open",
		TargetAgent: cmd.TargetAgent,
		AskedBy:     cmd.AskedBy,
		FileRefs:    fileRefs,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	return uc.repo.Save(ctx, item)
}

// Answer records an answer for an open Q&A entry.
func (uc *UseCases) Answer(ctx context.Context, cmd AnswerCmd) (QAItem, error) {
	if cmd.Channel == "" {
		return QAItem{}, fmt.Errorf("sessionqa: channel is required")
	}
	if cmd.EntryID == "" {
		return QAItem{}, fmt.Errorf("sessionqa: entry_id is required")
	}
	if len(cmd.Answer) == 0 || len(cmd.Answer) > 500 {
		return QAItem{}, fmt.Errorf("sessionqa: answer must be 1-500 characters")
	}
	if cmd.AnsweredBy == "" {
		return QAItem{}, fmt.Errorf("sessionqa: answered_by is required")
	}
	item, err := uc.repo.GetByEntryID(ctx, cmd.Channel, cmd.EntryID)
	if err != nil {
		return QAItem{}, err
	}
	if item.Status != "open" {
		return QAItem{}, fmt.Errorf("sessionqa: entry %s is not open (status: %s)", cmd.EntryID, item.Status)
	}
	item.Answer = cmd.Answer
	item.AnsweredBy = cmd.AnsweredBy
	item.Status = "answered"
	item.UpdatedAt = uc.clock()
	if len(cmd.FileRefs) > 0 {
		item.FileRefs = append(item.FileRefs, cmd.FileRefs...)
	}
	return uc.repo.Update(ctx, item)
}

// Decide records a binding decision for an answered Q&A entry.
func (uc *UseCases) Decide(ctx context.Context, cmd DecideCmd) (QAItem, error) {
	if cmd.Channel == "" {
		return QAItem{}, fmt.Errorf("sessionqa: channel is required")
	}
	if cmd.EntryID == "" {
		return QAItem{}, fmt.Errorf("sessionqa: entry_id is required")
	}
	if cmd.Decision == "" {
		return QAItem{}, fmt.Errorf("sessionqa: decision is required")
	}
	if cmd.DecidedBy == "" {
		return QAItem{}, fmt.Errorf("sessionqa: decided_by is required")
	}
	item, err := uc.repo.GetByEntryID(ctx, cmd.Channel, cmd.EntryID)
	if err != nil {
		return QAItem{}, err
	}
	if item.Status != "answered" {
		return QAItem{}, fmt.Errorf("sessionqa: entry %s is not answered (status: %s)", cmd.EntryID, item.Status)
	}
	item.Decision = cmd.Decision
	item.DecidedBy = cmd.DecidedBy
	item.Status = "decided"
	item.UpdatedAt = uc.clock()
	if len(cmd.FileRefs) > 0 {
		item.FileRefs = append(item.FileRefs, cmd.FileRefs...)
	}
	return uc.repo.Update(ctx, item)
}

// List returns Q&A items in a channel, optionally filtered by status.
func (uc *UseCases) List(ctx context.Context, cmd ListCmd) ([]QAItem, error) {
	if cmd.Channel == "" {
		return nil, fmt.Errorf("sessionqa: channel is required")
	}
	items, err := uc.repo.List(ctx, cmd.Channel, cmd.Status)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []QAItem{}
	}
	return items, nil
}

// Status returns the full details of a single Q&A entry.
func (uc *UseCases) Status(ctx context.Context, cmd StatusCmd) (QAItem, error) {
	if cmd.Channel == "" {
		return QAItem{}, fmt.Errorf("sessionqa: channel is required")
	}
	if cmd.EntryID == "" {
		return QAItem{}, fmt.Errorf("sessionqa: entry_id is required")
	}
	return uc.repo.GetByEntryID(ctx, cmd.Channel, cmd.EntryID)
}
