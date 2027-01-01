package formalspec

import (
	"strings"
	"testing"
)

func TestParseTraceJSONL_AndNegativeMutation(t *testing.T) {
	raw := []byte("{\"step\":1,\"action\":\"Init\",\"state\":{\"ok\":true}}\n{\"step\":2,\"action\":\"Next\",\"state\":{\"ok\":true}}\n")
	steps, err := ParseTraceJSONL(raw)
	if err != nil || len(steps) != 2 {
		t.Fatalf("expected 2 steps, got %v err=%v", steps, err)
	}
	mut, desc := BuildNegativeMutationTrace(steps)
	if len(mut) != 3 || mut[2].Action != IllegalMutationAction || !strings.Contains(desc, IllegalMutationAction) {
		t.Fatalf("unexpected mutated trace: %+v desc=%q", mut, desc)
	}
	if _, err := ParseTraceJSONL([]byte("{\"step\":2,\"action\":\"A\",\"state\":{}}\n{\"step\":2,\"action\":\"B\",\"state\":{}}\n")); err == nil {
		t.Fatal("expected non-monotonic step error")
	}
}

func TestCheckSpecWeakening(t *testing.T) {
	prev := "INVARIANT Safety\nPROPERTY Liveness\n"
	cur := "INVARIANT Safety\nSafe == TRUE\n"
	issues := CheckSpecWeakening(prev, cur)
	if len(issues) != 2 {
		t.Fatalf("expected 2 weakening issues, got %v", issues)
	}
}

func TestParseCoverageReport_GoAndJSON(t *testing.T) {
	goCov := []byte("mode: set\ngithub.com/example/app/internal/a.go:1.1,5.2 4 1\ngithub.com/example/app/internal/b.go:1.1,5.2 4 0\n")
	pcts, issues := ParseCoverageReport(goCov, []string{"internal/a.go", "internal/b.go", "internal/c.go"})
	if pcts["github.com/example/app/internal/a.go"] != 100 {
		t.Fatalf("unexpected go coverage map: %v", pcts)
	}
	if len(issues) != 2 {
		t.Fatalf("expected zero+missing coverage issues, got %v", issues)
	}

	jsonCov := []byte(`{"files":{"src/a.ts":80.5,"src/b.ts":0}}`)
	_, jIssues := ParseCoverageReport(jsonCov, []string{"src/a.ts", "src/b.ts"})
	if len(jIssues) != 1 || !strings.Contains(jIssues[0], "src/b.ts") {
		t.Fatalf("unexpected json coverage issues: %v", jIssues)
	}
}

func TestAttestationTamperAndScaffold(t *testing.T) {
	att := VerificationAttestation{
		SpecID: "vs-1", SyncCommit: "abc", PositiveTraceValid: true, NegativeMutationCaught: true,
	}
	att.AttestationSHA256 = att.ComputeAttestationHash()
	if !att.VerifyAttestationIntegrity() {
		t.Fatal("expected valid attestation hash")
	}
	spec := VerificationSpec{ID: "vs-1", Engine: "tlc-conformance", Attestation: &att}
	if gaps := ValidateMutations(spec); len(gaps) != 0 {
		t.Fatalf("expected 0 gaps for valid attestation, got %v", gaps)
	}
	att.NegativeMutationCaught = false
	if gaps := ValidateMutations(spec); len(gaps) < 2 {
		t.Fatalf("expected tampered + negative mutation gaps, got %v", gaps)
	}

	for _, lang := range []ConformanceLanguage{LangGo, LangTS, LangRust} {
		sc, err := RenderConformanceScaffold(ProptestScaffoldInput{
			SpecID: "vs-1", SpecModule: "Gate", Language: lang, Actions: []string{"Open"}, Invariants: []string{"Safety"},
		})
		if err != nil || !strings.Contains(sc.SpecTraceTLA, "MODULE GateTrace") || sc.StarterTest == "" {
			t.Fatalf("scaffold failed for %s: %+v err=%v", lang, sc, err)
		}
	}
}
