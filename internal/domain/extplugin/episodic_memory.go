package extplugin

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	// EpisodicMemoryContractID is the canonical contract ID for optional episodic memory plugins.
	EpisodicMemoryContractID = "mans.ukar.memory"
	// EpisodicMemoryContractVersion is the pinned contract version; unknown versions fail closed.
	EpisodicMemoryContractVersion = "1.0"
	// EpisodicMemoryActor is the calling party identity for Ukar.
	EpisodicMemoryActor = "ukar"
	// DefaultEpisodicRecallTimeoutMS enforces the sync fail-open latency ceiling.
	DefaultEpisodicRecallTimeoutMS = 150
	// MaxEpisodicConsultPeers caps explicit read-only peer consultations on recall.
	MaxEpisodicConsultPeers = 4
	// MaxEpisodicRecallHits caps recall hits per request.
	MaxEpisodicRecallHits = 16
	// MinEpisodicRecallBytes is the minimum recall response byte cap.
	MinEpisodicRecallBytes = 256
	// MaxEpisodicRecallBytes is the maximum recall response byte cap.
	MaxEpisodicRecallBytes = 6144
)

const (
	GradeObservedFact  = "OBSERVED_FACT"
	GradeQuarantined   = "QUARANTINED"
	GradeCertifiedRule = "CERTIFIED_RULE"
)

var (
	// ErrEpistemicCeiling is returned when actor "ukar" attempts a disallowed epistemic grade.
	ErrEpistemicCeiling = errors.New("episodic memory: epistemic grade exceeds actor ceiling")
	// ErrInvalidContractRequest is returned when a contract payload fails validation before I/O.
	ErrInvalidContractRequest = errors.New("episodic memory: invalid contract request")
	// ErrWorkspaceConfinement is returned when a remote sidecar denies cross-workspace access.
	ErrWorkspaceConfinement = errors.New("episodic memory: workspace confinement denied")

	wsSlugRE = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9_-]|\.[a-zA-Z0-9_-])*$`)
	idRE     = regexp.MustCompile(`^[A-Za-z0-9._:-]+$`)
	hexHash  = regexp.MustCompile(`^[0-9a-fA-F]{16,64}$`)
)

// EpisodicProvenance carries optional correlation metadata for contract calls.
type EpisodicProvenance struct {
	SprintID     string `json:"sprint_id,omitempty"`
	CardID       string `json:"card_id,omitempty"`
	TaskID       string `json:"task_id,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	EvidenceHash string `json:"evidence_hash,omitempty"`
}

// EpisodeRecallRequest mirrors op="episode_recall" of mans.ukar.memory v1.0.
type EpisodeRecallRequest struct {
	CorrelationID   string              `json:"correlation_id"`
	Workspace       string              `json:"workspace,omitempty"`
	Consult         []string            `json:"consult,omitempty"`
	EpistemicGrade  string              `json:"epistemic_grade,omitempty"`
	Provenance      *EpisodicProvenance `json:"provenance,omitempty"`
	Topic           string              `json:"topic,omitempty"`
	SprintID        string              `json:"sprint_id,omitempty"`
	CardID          string              `json:"card_id,omitempty"`
	Query           string              `json:"query,omitempty"`
	MaxHits         int                 `json:"max_hits,omitempty"`
	MaxBytes        int                 `json:"max_bytes,omitempty"`
	IncludeAntigens bool                `json:"include_antigens,omitempty"`
	IncludeResident bool                `json:"include_resident,omitempty"`
}

// EpisodicHit captures one recalled episode or consolidated lesson returned by the plugin.
type EpisodicHit struct {
	EpisodeID       int64  `json:"episode_id,omitempty"`
	Topic           string `json:"topic,omitempty"`
	Kind            string `json:"kind,omitempty"`
	Outcome         string `json:"outcome,omitempty"`
	Summary         string `json:"summary,omitempty"`
	Note            string `json:"note,omitempty"`
	Lesson          string `json:"lesson,omitempty"`
	FailedAttempt   string `json:"failed_attempt,omitempty"`
	WorkingSolution string `json:"working_solution,omitempty"`
	Recipe          string `json:"recipe,omitempty"`
	Workspace       string `json:"workspace,omitempty"`
}

// LymphaticMarker captures an unresolved antigen or positive pattern from immune memory.
type LymphaticMarker struct {
	ID              string `json:"id,omitempty"`
	AntigenID       string `json:"antigen_id,omitempty"`
	Status          string `json:"status,omitempty"`
	Kind            string `json:"kind,omitempty"`
	Specialty       string `json:"specialty,omitempty"`
	PositivePattern string `json:"positive_pattern_id,omitempty"`
	Summary         string `json:"summary,omitempty"`
	SolutionSummary string `json:"solution_summary,omitempty"`
}

// PeerConsultation captures an explicit read-only peer workspace hit on episode_recall.
type PeerConsultation struct {
	Workspace string `json:"workspace,omitempty"`
	EpisodeID int64  `json:"episode_id,omitempty"`
	Topic     string `json:"topic,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Outcome   string `json:"outcome,omitempty"`
	Summary   string `json:"summary,omitempty"`
	Note      string `json:"note,omitempty"`
}

// EpisodeRecallResponse mirrors the structured result of op="episode_recall".
type EpisodeRecallResponse struct {
	OK                bool               `json:"ok"`
	ContractID        string             `json:"contract_id"`
	ContractVersion   string             `json:"contract_version"`
	Op                string             `json:"op"`
	CorrelationID     string             `json:"correlation_id"`
	Workspace         string             `json:"workspace,omitempty"`
	Episodes          []EpisodicHit      `json:"episodes,omitempty"`
	AntiPatterns      []EpisodicHit      `json:"anti_patterns,omitempty"`
	LymphaticMarkers  []LymphaticMarker  `json:"lymphatic_markers,omitempty"`
	PeerConsultations []PeerConsultation `json:"peer_consultations,omitempty"`
	ResidentBlock     string             `json:"resident_block,omitempty"`
	Total             int                `json:"total"`
	Truncated         bool               `json:"truncated,omitempty"`
	Error             string             `json:"error,omitempty"`
	Code              int                `json:"code,omitempty"`
}

// SegmentRecordRequest mirrors op="segment_record" of mans.ukar.memory v1.0.
type SegmentRecordRequest struct {
	CorrelationID   string              `json:"correlation_id"`
	IdempotencyKey  string              `json:"idempotency_key"`
	Workspace       string              `json:"workspace,omitempty"`
	Consult         []string            `json:"consult,omitempty"`
	EpistemicGrade  string              `json:"epistemic_grade,omitempty"`
	Provenance      *EpisodicProvenance `json:"provenance,omitempty"`
	Topic           string              `json:"topic,omitempty"`
	SprintID        string              `json:"sprint_id,omitempty"`
	CardID          string              `json:"card_id,omitempty"`
	Kind            string              `json:"kind,omitempty"`
	Outcome         string              `json:"outcome,omitempty"`
	Note            string              `json:"note,omitempty"`
	Problem         string              `json:"problem,omitempty"`
	FailedAttempt   string              `json:"failed_attempt,omitempty"`
	WorkingSolution string              `json:"working_solution,omitempty"`
	Lesson          string              `json:"lesson,omitempty"`
	AntigenID       string              `json:"antigen_id,omitempty"`
	DurationSec     int                 `json:"duration_sec,omitempty"`
}

// EpisodeConsolidateRequest mirrors op="episode_consolidate" of mans.ukar.memory v1.0.
type EpisodeConsolidateRequest struct {
	CorrelationID    string              `json:"correlation_id"`
	IdempotencyKey   string              `json:"idempotency_key"`
	Workspace        string              `json:"workspace,omitempty"`
	Consult          []string            `json:"consult,omitempty"`
	EpistemicGrade   string              `json:"epistemic_grade,omitempty"`
	Provenance       *EpisodicProvenance `json:"provenance,omitempty"`
	EpisodeID        int64               `json:"episode_id"`
	Topic            string              `json:"topic,omitempty"`
	Recipe           string              `json:"recipe,omitempty"`
	Outcome          string              `json:"outcome"`
	RunSleep         bool                `json:"run_sleep,omitempty"`
	MaxResidentBytes int                 `json:"max_resident_bytes,omitempty"`
}

// AntigenResolveRequest mirrors op="antigen_resolve" of mans.ukar.memory v1.0.
type AntigenResolveRequest struct {
	CorrelationID     string              `json:"correlation_id"`
	IdempotencyKey    string              `json:"idempotency_key"`
	Workspace         string              `json:"workspace,omitempty"`
	Consult           []string            `json:"consult,omitempty"`
	EpistemicGrade    string              `json:"epistemic_grade,omitempty"`
	Provenance        *EpisodicProvenance `json:"provenance,omitempty"`
	AntigenID         string              `json:"antigen_id"`
	PositivePatternID string              `json:"positive_pattern_id"`
	Specialty         string              `json:"specialty,omitempty"`
	SolutionSummary   string              `json:"solution_summary"`
}

// EpisodicMutationResponse captures the common result for mutating contract ops.
type EpisodicMutationResponse struct {
	OK              bool   `json:"ok"`
	ContractID      string `json:"contract_id"`
	ContractVersion string `json:"contract_version"`
	Op              string `json:"op"`
	CorrelationID   string `json:"correlation_id"`
	EpisodeID       int64  `json:"episode_id,omitempty"`
	Deduplicated    bool   `json:"deduplicated,omitempty"`
	SleepPhase      string `json:"sleep_phase,omitempty"`
	Outcome         string `json:"outcome,omitempty"`
	Error           string `json:"error,omitempty"`
	Code            int    `json:"code,omitempty"`
}

// EpisodicMemoryPort is the optional out-of-process episodic memory contract port.
type EpisodicMemoryPort interface {
	EpisodeRecall(ctx context.Context, req EpisodeRecallRequest) (EpisodeRecallResponse, error)
	SegmentRecord(ctx context.Context, req SegmentRecordRequest) (EpisodicMutationResponse, error)
	EpisodeConsolidate(ctx context.Context, req EpisodeConsolidateRequest) (EpisodicMutationResponse, error)
	AntigenResolve(ctx context.Context, req AntigenResolveRequest) (EpisodicMutationResponse, error)
	Close() error
}

func validateSlug(field, value string) error {
	if value == "" {
		return nil
	}
	if len(value) > 63 || !wsSlugRE.MatchString(value) {
		return fmt.Errorf("%w: invalid %s slug %q", ErrInvalidContractRequest, field, value)
	}
	return nil
}

func validateID(field, value string, required bool) error {
	if value == "" {
		if required {
			return fmt.Errorf("%w: %s is required", ErrInvalidContractRequest, field)
		}
		return nil
	}
	if len(value) > 63 || !idRE.MatchString(value) {
		return fmt.Errorf("%w: invalid %s %q", ErrInvalidContractRequest, field, value)
	}
	return nil
}

func validateGrade(op, grade string) error {
	if grade == "" || grade == GradeObservedFact {
		return nil
	}
	if grade == GradeCertifiedRule {
		return fmt.Errorf("%w: %s cannot be submitted by actor %q", ErrEpistemicCeiling, grade, EpisodicMemoryActor)
	}
	if grade == GradeQuarantined && op == "segment_record" {
		return nil
	}
	if grade == GradeQuarantined {
		return fmt.Errorf("%w: %s is allowed only on segment_record", ErrEpistemicCeiling, grade)
	}
	return fmt.Errorf("%w: unknown epistemic_grade %q", ErrInvalidContractRequest, grade)
}

func validateProvenance(p *EpisodicProvenance) error {
	if p == nil {
		return nil
	}
	for _, f := range []struct{ name, val string }{
		{"provenance.sprint_id", p.SprintID},
		{"provenance.card_id", p.CardID},
		{"provenance.task_id", p.TaskID},
		{"provenance.session_id", p.SessionID},
	} {
		if err := validateID(f.name, f.val, false); err != nil {
			return err
		}
	}
	if p.EvidenceHash != "" && !hexHash.MatchString(p.EvidenceHash) {
		return fmt.Errorf("%w: invalid provenance.evidence_hash", ErrInvalidContractRequest)
	}
	return nil
}

// ValidateRecallRequest enforces mans.ukar.memory v1.0 constraints for episode_recall.
func ValidateRecallRequest(req EpisodeRecallRequest) error {
	if err := validateID("correlation_id", req.CorrelationID, true); err != nil {
		return err
	}
	if err := validateSlug("workspace", req.Workspace); err != nil {
		return err
	}
	if len(req.Consult) > MaxEpisodicConsultPeers {
		return fmt.Errorf("%w: consult exceeds max %d peers", ErrInvalidContractRequest, MaxEpisodicConsultPeers)
	}
	for _, peer := range req.Consult {
		if peer == "" || len(peer) > 63 || !wsSlugRE.MatchString(peer) {
			return fmt.Errorf("%w: invalid consult peer %q", ErrInvalidContractRequest, peer)
		}
	}
	if err := validateGrade("episode_recall", req.EpistemicGrade); err != nil {
		return err
	}
	if err := validateProvenance(req.Provenance); err != nil {
		return err
	}
	if err := validateID("sprint_id", req.SprintID, false); err != nil {
		return err
	}
	if err := validateID("card_id", req.CardID, false); err != nil {
		return err
	}
	if len(req.Topic) > 63 || len(req.Query) > 255 {
		return fmt.Errorf("%w: topic or query exceeds max length", ErrInvalidContractRequest)
	}
	if req.MaxHits != 0 && (req.MaxHits < 1 || req.MaxHits > MaxEpisodicRecallHits) {
		return fmt.Errorf("%w: max_hits must be in [1,%d]", ErrInvalidContractRequest, MaxEpisodicRecallHits)
	}
	if req.MaxBytes != 0 && (req.MaxBytes < MinEpisodicRecallBytes || req.MaxBytes > MaxEpisodicRecallBytes) {
		return fmt.Errorf("%w: max_bytes must be in [%d,%d]", ErrInvalidContractRequest, MinEpisodicRecallBytes, MaxEpisodicRecallBytes)
	}
	return nil
}

func validateMutationEnvelope(op, corrID, idemKey, ws string, consult []string, grade string, prov *EpisodicProvenance) error {
	if err := validateID("correlation_id", corrID, true); err != nil {
		return err
	}
	if err := validateID("idempotency_key", idemKey, true); err != nil {
		return err
	}
	if err := validateSlug("workspace", ws); err != nil {
		return err
	}
	if len(consult) > 0 {
		return fmt.Errorf("%w: consult is forbidden on mutating op %s", ErrInvalidContractRequest, op)
	}
	if err := validateGrade(op, grade); err != nil {
		return err
	}
	return validateProvenance(prov)
}

// ValidateSegmentRecordRequest enforces mans.ukar.memory v1.0 constraints for segment_record.
func ValidateSegmentRecordRequest(req SegmentRecordRequest) error {
	if err := validateMutationEnvelope("segment_record", req.CorrelationID, req.IdempotencyKey, req.Workspace, req.Consult, req.EpistemicGrade, req.Provenance); err != nil {
		return err
	}
	if err := validateID("sprint_id", req.SprintID, false); err != nil {
		return err
	}
	if err := validateID("card_id", req.CardID, false); err != nil {
		return err
	}
	if err := validateID("antigen_id", req.AntigenID, false); err != nil {
		return err
	}
	if req.Kind != "" {
		switch req.Kind {
		case "decision", "lesson", "problem", "failed_attempt", "working_solution", "result":
		default:
			return fmt.Errorf("%w: invalid segment kind %q", ErrInvalidContractRequest, req.Kind)
		}
	}
	if req.DurationSec < 0 || req.DurationSec > 86400 {
		return fmt.Errorf("%w: duration_sec out of range", ErrInvalidContractRequest)
	}
	if len(req.Topic) > 63 || len(req.Note) > 383 || len(req.Problem) > 383 || len(req.FailedAttempt) > 383 || len(req.WorkingSolution) > 383 || len(req.Lesson) > 383 {
		return fmt.Errorf("%w: text field exceeds contract max length", ErrInvalidContractRequest)
	}
	return nil
}

// ValidateConsolidateRequest enforces mans.ukar.memory v1.0 constraints for episode_consolidate.
func ValidateConsolidateRequest(req EpisodeConsolidateRequest) error {
	if err := validateMutationEnvelope("episode_consolidate", req.CorrelationID, req.IdempotencyKey, req.Workspace, req.Consult, req.EpistemicGrade, req.Provenance); err != nil {
		return err
	}
	if req.EpisodeID < 1 {
		return fmt.Errorf("%w: episode_id must be >= 1", ErrInvalidContractRequest)
	}
	switch req.Outcome {
	case "succeeded", "failed", "revised":
	default:
		return fmt.Errorf("%w: invalid outcome %q", ErrInvalidContractRequest, req.Outcome)
	}
	if req.MaxResidentBytes != 0 && (req.MaxResidentBytes < 256 || req.MaxResidentBytes > 2048) {
		return fmt.Errorf("%w: max_resident_bytes must be in [256,2048]", ErrInvalidContractRequest)
	}
	if len(req.Topic) > 63 || len(req.Recipe) > 127 {
		return fmt.Errorf("%w: topic or recipe exceeds max length", ErrInvalidContractRequest)
	}
	return nil
}

// ValidateAntigenResolveRequest enforces mans.ukar.memory v1.0 constraints for antigen_resolve.
func ValidateAntigenResolveRequest(req AntigenResolveRequest) error {
	if err := validateMutationEnvelope("antigen_resolve", req.CorrelationID, req.IdempotencyKey, req.Workspace, req.Consult, req.EpistemicGrade, req.Provenance); err != nil {
		return err
	}
	if err := validateID("antigen_id", req.AntigenID, true); err != nil {
		return err
	}
	if err := validateID("positive_pattern_id", req.PositivePatternID, true); err != nil {
		return err
	}
	if req.Specialty != "" && (len(req.Specialty) > 47 || !idRE.MatchString(req.Specialty)) {
		return fmt.Errorf("%w: invalid specialty %q", ErrInvalidContractRequest, req.Specialty)
	}
	if strings.TrimSpace(req.SolutionSummary) == "" || len(req.SolutionSummary) > 127 {
		return fmt.Errorf("%w: solution_summary must be 1..127 bytes", ErrInvalidContractRequest)
	}
	return nil
}
