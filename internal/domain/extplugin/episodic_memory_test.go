package extplugin

import (
	"errors"
	"testing"
)

func TestValidateRecallRequest(t *testing.T) {
	ok := EpisodeRecallRequest{
		CorrelationID: "rec-1",
		Workspace:     "ukar-ws.1",
		Consult:       []string{"peer-ro"},
		MaxHits:       6,
		MaxBytes:      2048,
	}
	if err := ValidateRecallRequest(ok); err != nil {
		t.Fatalf("valid recall rejected: %v", err)
	}

	cases := []struct {
		name string
		req  EpisodeRecallRequest
		want error
	}{
		{"missing correlation", EpisodeRecallRequest{}, ErrInvalidContractRequest},
		{"workspace traversal", EpisodeRecallRequest{CorrelationID: "r1", Workspace: "../escape"}, ErrInvalidContractRequest},
		{"too many peers", EpisodeRecallRequest{CorrelationID: "r2", Consult: []string{"a", "b", "c", "d", "e"}}, ErrInvalidContractRequest},
		{"certified rule blocked", EpisodeRecallRequest{CorrelationID: "r3", EpistemicGrade: GradeCertifiedRule}, ErrEpistemicCeiling},
		{"quarantined on recall blocked", EpisodeRecallRequest{CorrelationID: "r4", EpistemicGrade: GradeQuarantined}, ErrEpistemicCeiling},
		{"max_hits overflow", EpisodeRecallRequest{CorrelationID: "r5", MaxHits: 17}, ErrInvalidContractRequest},
		{"max_bytes underflow", EpisodeRecallRequest{CorrelationID: "r6", MaxBytes: 128}, ErrInvalidContractRequest},
	}
	for _, tc := range cases {
		if err := ValidateRecallRequest(tc.req); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestValidateMutations(t *testing.T) {
	if err := ValidateSegmentRecordRequest(SegmentRecordRequest{
		CorrelationID: "s1", IdempotencyKey: "ik-1", EpistemicGrade: GradeQuarantined, Note: "staging",
	}); err != nil {
		t.Fatalf("quarantined segment_record should pass: %v", err)
	}
	if err := ValidateSegmentRecordRequest(SegmentRecordRequest{
		CorrelationID: "s2", Note: "missing key",
	}); !errors.Is(err, ErrInvalidContractRequest) {
		t.Fatalf("missing idempotency_key must fail, got %v", err)
	}
	if err := ValidateSegmentRecordRequest(SegmentRecordRequest{
		CorrelationID: "s3", IdempotencyKey: "ik-3", Consult: []string{"peer"},
	}); !errors.Is(err, ErrInvalidContractRequest) {
		t.Fatalf("consult on mutation must fail, got %v", err)
	}
	if err := ValidateConsolidateRequest(EpisodeConsolidateRequest{
		CorrelationID: "c1", IdempotencyKey: "ik-c1", EpisodeID: 1, Outcome: "succeeded", EpistemicGrade: GradeQuarantined,
	}); !errors.Is(err, ErrEpistemicCeiling) {
		t.Fatalf("quarantined consolidate must fail, got %v", err)
	}
	if err := ValidateConsolidateRequest(EpisodeConsolidateRequest{
		CorrelationID: "c2", IdempotencyKey: "ik-c2", EpisodeID: 1, Outcome: "open",
	}); !errors.Is(err, ErrInvalidContractRequest) {
		t.Fatalf("open outcome on consolidate must fail, got %v", err)
	}
	if err := ValidateAntigenResolveRequest(AntigenResolveRequest{
		CorrelationID: "a1", IdempotencyKey: "ik-a1", AntigenID: "AG-1", PositivePatternID: "PP-1", SolutionSummary: "ok",
	}); err != nil {
		t.Fatalf("valid antigen_resolve rejected: %v", err)
	}
	if err := ValidateAntigenResolveRequest(AntigenResolveRequest{
		CorrelationID: "a2", IdempotencyKey: "ik-a2", AntigenID: "AG-1", PositivePatternID: "PP-1", SolutionSummary: "",
	}); !errors.Is(err, ErrInvalidContractRequest) {
		t.Fatalf("empty solution_summary must fail, got %v", err)
	}
	if err := ValidateSegmentRecordRequest(SegmentRecordRequest{
		CorrelationID: "s4", IdempotencyKey: "ik-4", Kind: "kb_lesson", Note: "invalid",
	}); !errors.Is(err, ErrInvalidContractRequest) {
		t.Fatalf("invalid segment kind kb_lesson must fail, got %v", err)
	}
	if err := ValidateSegmentRecordRequest(SegmentRecordRequest{
		CorrelationID: "s5", IdempotencyKey: "ik-5", Kind: "lesson", Note: "valid",
	}); err != nil {
		t.Fatalf("valid segment kind lesson rejected: %v", err)
	}
}
