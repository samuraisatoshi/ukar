package formalspec

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/formalspec"
)

type stubConfHasher map[string]string

func (h stubConfHasher) HeadCommit(context.Context) (string, error) { return "deadbeef", nil }
func (h stubConfHasher) HashFile(_ context.Context, rel string) (string, error) {
	return h[rel], nil
}

type stubConfStore map[string]domain.VerificationSpec

func (s stubConfStore) Save(_ context.Context, sp domain.VerificationSpec) error {
	s[sp.ID] = sp
	return nil
}
func (s stubConfStore) Load(_ context.Context, id string) (domain.VerificationSpec, error) {
	return s[id], nil
}
func (s stubConfStore) ListByCard(_ context.Context, cardID string) ([]domain.VerificationSpec, error) {
	var out []domain.VerificationSpec
	for _, sp := range s {
		if sp.CardID == cardID {
			out = append(out, sp)
		}
	}
	return out, nil
}

type fakeModelChecker struct {
	results []domain.CheckResult
	calls   int
}

func (f *fakeModelChecker) Engine() (domain.EngineInfo, error) {
	return domain.EngineInfo{Name: "tlc-rs", Version: "0.10.1", SHA256: "abc"}, nil
}

func (f *fakeModelChecker) Check(_ context.Context, _ domain.CheckRequest) (domain.CheckResult, error) {
	idx := f.calls
	f.calls++
	if idx < len(f.results) {
		return f.results[idx], nil
	}
	return domain.CheckResult{Valid: true, Class: domain.ClassOK}, nil
}

func (f *fakeModelChecker) Parse(_ context.Context, _ string) (domain.ParseResult, error) {
	return domain.ParseResult{Valid: true}, nil
}

func setupConformanceDir(t *testing.T) (string, ConformanceVerifyRequest) {
	t.Helper()
	root := t.TempDir()
	mustWrite := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("spec/Gate.tla", "---- MODULE Gate ----\nINVARIANT Safety\n====\n")
	mustWrite("spec/GateTrace.tla", "---- MODULE GateTrace ----\n====\n")
	mustWrite("spec/GateTrace.cfg", "SPECIFICATION SpecTrace\n")
	mustWrite("spec/trace.jsonl", "{\"step\":1,\"action\":\"Open\",\"state\":{\"open\":true}}\n")
	mustWrite("internal/gate.go", "package internal\n")
	return root, ConformanceVerifyRequest{
		WorkspaceID:       "ws-1",
		SpecID:            "vs-gate",
		CardID:            "CD-1",
		SpecPath:          "spec/Gate.tla",
		TraceSpecPath:     "spec/GateTrace.tla",
		TraceConfigPath:   "spec/GateTrace.cfg",
		TracePath:         "spec/trace.jsonl",
		CoveredFiles:      []string{"internal/gate.go"},
		CoveragePctByFile: map[string]float64{"internal/gate.go": 85.0},
	}
}

func TestConformanceService_HappyPathAndFailClosedCases(t *testing.T) {
	ctx := context.Background()
	root, req := setupConformanceDir(t)
	store := stubConfStore{}
	hasher := stubConfHasher{"internal/gate.go": "h1"}

	// 1. Happy path: positive passes, negative mutation caught, coverage > 0%.
	mc := &fakeModelChecker{results: []domain.CheckResult{
		{Valid: true, Class: domain.ClassOK, Engine: domain.EngineInfo{Name: "tlc-rs", Version: "0.10.1"}},
		{Valid: false, Class: domain.ClassInvariant, ExitCode: 12},
	}}
	res, err := NewConformanceService(root, hasher, store, mc, nil).VerifyConformance(ctx, req)
	if err != nil || !res.Passed || !res.Attestation.VerifyAttestationIntegrity() {
		t.Fatalf("expected passed signed attestation, got %+v err=%v", res, err)
	}

	// 2. Tautological validator: negative trace also passes -> fail closed.
	mcTaut := &fakeModelChecker{results: []domain.CheckResult{
		{Valid: true, Class: domain.ClassOK},
		{Valid: true, Class: domain.ClassOK},
	}}
	res2, err := NewConformanceService(root, hasher, store, mcTaut, nil).VerifyConformance(ctx, req)
	if err != nil || res2.Passed || res2.Attestation.NegativeMutationCaught {
		t.Fatalf("expected tautology rejection, got %+v err=%v", res2, err)
	}

	// 3. Zero coverage mock adapter -> fail closed.
	reqZero := req
	reqZero.CoveragePctByFile = map[string]float64{"internal/gate.go": 0}
	mcCov := &fakeModelChecker{results: []domain.CheckResult{{Valid: true}, {Valid: false, ExitCode: 12}}}
	res3, err := NewConformanceService(root, hasher, store, mcCov, nil).VerifyConformance(ctx, reqZero)
	if err != nil || res3.Passed || !strings.Contains(strings.Join(res3.Issues, ";"), "coverage") {
		t.Fatalf("expected coverage failure, got %+v err=%v", res3, err)
	}

	// 4. Spec weakening -> fail closed.
	reqWeak := req
	reqWeak.PrevSpecTLA = "INVARIANT Safety\nINVARIANT Extra\n"
	mcWeak := &fakeModelChecker{results: []domain.CheckResult{{Valid: true}, {Valid: false, ExitCode: 12}}}
	res4, err := NewConformanceService(root, hasher, store, mcWeak, nil).VerifyConformance(ctx, reqWeak)
	if err != nil || res4.Passed || len(res4.Attestation.SpecWeakeningIssues) == 0 {
		t.Fatalf("expected weakening failure, got %+v err=%v", res4, err)
	}
}
