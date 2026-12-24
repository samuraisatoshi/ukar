package formalspec

import (
	"strings"
	"testing"
)

func TestValidateMutations_RejectsGapsAndUncaught(t *testing.T) {
	spec, err := ScaffoldVerificationSpec(
		"vs-1", "CD-SWARM-14", "Drift Gate", "spock", "abc123",
		[]string{"internal/a.go"}, map[string]string{"internal/a.go": "h1"},
		[]string{"NoStaleSpec"},
	)
	if err != nil {
		t.Fatalf("Scaffold: %v", err)
	}
	if gaps := ValidateMutations(spec); len(gaps) == 0 {
		t.Fatal("expected uncaught mutation gap on fresh scaffold")
	}
	spec.Mutations[0].Caught = true
	if gaps := ValidateMutations(spec); len(gaps) != 0 {
		t.Fatalf("expected 0 gaps once caught, got %v", gaps)
	}
	stub := RenderSpockVerificationStub(spec)
	if !strings.Contains(stub, "// sync_commit: abc123") || !strings.Contains(stub, "model bug_nostalespec") {
		t.Fatalf("stub missing sync_commit or negative mutation model:\n%s", stub)
	}
}

func TestDetectDrift_DetectsChangedAndMissingFiles(t *testing.T) {
	spec := VerificationSpec{
		ID:           "vs-2",
		CardID:       "CD-SWARM-14",
		SyncCommit:   "c1",
		CoveredFiles: []string{"a.go", "b.go"},
		FileHashes:   map[string]string{"a.go": "ha1", "b.go": "hb1"},
		Invariants:   []string{"inv1"},
		Mutations:    []MutationCheck{{ID: "m1", Invariant: "inv1", Caught: true}},
	}
	clean := DetectDrift(spec, "c1", map[string]string{"a.go": "ha1", "b.go": "hb1"})
	if clean.HasDrift {
		t.Fatalf("expected no drift, got %+v", clean)
	}
	drifted := DetectDrift(spec, "c2", map[string]string{"a.go": "ha2"})
	if !drifted.HasDrift || len(drifted.ChangedFiles) != 1 || len(drifted.MissingFiles) != 1 {
		t.Fatalf("expected changed a.go and missing b.go, got %+v", drifted)
	}
}
