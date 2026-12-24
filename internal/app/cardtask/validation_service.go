// Package cardtask — ValidationService (RF-17): validates teammate delivery
// against the parent Card's acceptance criteria.
package cardtask

import (
	"context"
	"fmt"
	"strings"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/skilltelemetry"
)

// ValidateRequest carries the evaluation results submitted by the MCP caller.
type ValidateRequest struct {
	TaskID              string
	Approved            bool
	Report              string
	ViolatedCriteria    []string
	PremiseID           string
	PremiseVerifiedID   string
	PremiseEvidenceKind string
	PremiseNotes        string
}

// ValidateResult is returned to the caller after validation.
type ValidateResult struct {
	TaskID               string     `json:"task_id"`
	Approved             bool       `json:"approved"`
	ValidationReport     string     `json:"validation_report"`
	ValidatedAt          *time.Time `json:"validated_at,omitempty"`
	ConsecutiveFailures  int        `json:"consecutive_failures,omitempty"`
	PremiseCheckRequired bool       `json:"premise_check_required,omitempty"`
}

// TelemetryResolver is the narrow port ValidationService needs to resolve
// skilltelemetry invocations tied to a rejected cardtask — satisfied by
// *skilltelemetryapp.TelemetryService (ResolveByCardTask).
type TelemetryResolver interface {
	ResolveByCardTask(ctx context.Context, cardTaskID string, outcome skilltelemetry.Outcome) error
}

// ValidationService evaluates CardTask deliveries against Card-level criteria.
type ValidationService struct {
	repo              domain.CardTaskRepository
	cards             CardReader
	clock             func() time.Time
	telemetryResolver TelemetryResolver
}

// NewValidationService constructs the service.
func NewValidationService(repo domain.CardTaskRepository, cards CardReader) *ValidationService {
	return &ValidationService{repo: repo, cards: cards, clock: time.Now}
}

// SetTelemetryResolver wires the skilltelemetry outcome-resolution hook
// (CD-SKILLTELEMETRY-DOMAIN-HOOK). nil is a deliberate incremental-rollout
// choice, not a bug: until this is wired (cmd/ukar-core, a later card),
// Validate behaves exactly as before — the FSM/report behavior and the
// telemetry hook are independently useful.
func (s *ValidationService) SetTelemetryResolver(tr TelemetryResolver) { s.telemetryResolver = tr }

// Validate evaluates the teammate delivery for taskID.
// Approved → validated + ValidatedAt set. Rejected → stays doing + report stored.
func (s *ValidationService) Validate(ctx context.Context, req ValidateRequest) (ValidateResult, error) {
	if req.TaskID == "" {
		return ValidateResult{}, fmt.Errorf("validate: task_id required")
	}
	task, err := s.repo.Get(ctx, req.TaskID)
	if err != nil {
		return ValidateResult{}, fmt.Errorf("validate: get task: %w", err)
	}
	if task.Status != domain.StatusDoing {
		// Wrap the FSM sentinel so the HTTP layer answers 422, not an opaque
		// 500 (CD-CARDTASK-DECOMPOSE-500).
		return ValidateResult{}, fmt.Errorf("validate: task %s is %s — must be doing: %w", req.TaskID, task.Status, domain.ErrInvalidTransition)
	}

	card, err := s.cards.Summary(ctx, task.CardID)
	if err != nil {
		return ValidateResult{}, fmt.Errorf("validate: load card %s: %w", task.CardID, err)
	}

	// Attack-the-Premise gate (CD-SWARM-06): block blind retries after 2 failures
	// until a distinct root premise is verified with measured evidence.
	if task.PremiseCheckRequired {
		if req.PremiseVerifiedID == "" {
			return ValidateResult{}, task.CheckRetryAllowed()
		}
		if err := task.VerifyRootPremise(req.PremiseVerifiedID, req.PremiseEvidenceKind, req.PremiseNotes); err != nil {
			return ValidateResult{}, err
		}
	}

	report := buildValidationReport(req, card.AcceptanceCriteria)
	task.ValidationReport = report

	if req.Approved {
		task.ResetValidationFailures()
		if err := task.Transition(domain.StatusValidated); err != nil {
			return ValidateResult{}, fmt.Errorf("validate: transition: %w", err)
		}
		now := s.clock()
		task.ValidatedAt = now
		if err := s.repo.Update(ctx, task); err != nil {
			return ValidateResult{}, fmt.Errorf("validate: update: %w", err)
		}
		return ValidateResult{TaskID: req.TaskID, Approved: true, ValidationReport: report, ValidatedAt: &now}, nil
	}

	task.RecordValidationFailure(req.PremiseID)
	if err := s.repo.Update(ctx, task); err != nil {
		return ValidateResult{}, fmt.Errorf("validate: update: %w", err)
	}
	if s.telemetryResolver != nil {
		if err := s.telemetryResolver.ResolveByCardTask(ctx, req.TaskID, skilltelemetry.OutcomeFailure); err != nil {
			return ValidateResult{}, fmt.Errorf("validate: resolve telemetry: %w", err)
		}
	}
	return ValidateResult{
		TaskID:               req.TaskID,
		Approved:             false,
		ValidationReport:     report,
		ConsecutiveFailures:  task.ConsecutiveFailures,
		PremiseCheckRequired: task.PremiseCheckRequired,
	}, nil
}

func buildValidationReport(req ValidateRequest, cardCriteria []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "task_id: %s\napproved: %v\n\n", req.TaskID, req.Approved)
	if req.Report != "" {
		b.WriteString("## Evidence\n" + req.Report + "\n\n")
	}
	if len(cardCriteria) > 0 {
		b.WriteString("## Card acceptance criteria\n")
		for _, c := range cardCriteria {
			b.WriteString("- " + c + "\n")
		}
		b.WriteString("\n")
	}
	if !req.Approved && len(req.ViolatedCriteria) > 0 {
		b.WriteString("## Violated criteria\n")
		for _, v := range req.ViolatedCriteria {
			b.WriteString("- " + v + "\n")
		}
	}
	return b.String()
}
