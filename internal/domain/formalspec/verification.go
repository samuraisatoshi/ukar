package formalspec

import (
	"fmt"
	"sort"
	"strings"
)

// MutationCheck verifies that a negative mutation targeting one invariant fails as expected.
type MutationCheck struct {
	ID        string `json:"id"`
	Invariant string `json:"invariant"`
	Mutation  string `json:"mutation"`
	Caught    bool   `json:"caught"`
}

// VerificationSpec binds a real-surface or formal verification spec to covered files and sync commit.
type VerificationSpec struct {
	ID           string            `json:"id"`
	CardID       string            `json:"card_id,omitempty"`
	Title        string            `json:"title"`
	Engine       string            `json:"engine"` // "spock" | "real-surface"
	SyncCommit   string            `json:"sync_commit"`
	CoveredFiles []string          `json:"covered_files"`
	FileHashes   map[string]string `json:"file_hashes"`
	Invariants   []string          `json:"invariants"`
	Mutations    []MutationCheck   `json:"mutations"`
}

// DriftReport summarizes staleness and mutation-coverage issues on one VerificationSpec.
type DriftReport struct {
	SpecID        string   `json:"spec_id"`
	CardID        string   `json:"card_id,omitempty"`
	SyncCommit    string   `json:"sync_commit"`
	CurrentCommit string   `json:"current_commit"`
	ChangedFiles  []string `json:"changed_files,omitempty"`
	MissingFiles  []string `json:"missing_files,omitempty"`
	MutationGaps  []string `json:"mutation_gaps,omitempty"`
	HasDrift      bool     `json:"has_drift"`
}

// ValidateMutations verifies that every invariant has at least one negative mutation
// and that every declared mutation was caught (failed on the broken variant).
func ValidateMutations(spec VerificationSpec) []string {
	var gaps []string
	if len(spec.Mutations) == 0 {
		return []string{"at least one negative mutation check is required"}
	}
	covered := make(map[string]bool, len(spec.Invariants))
	for _, m := range spec.Mutations {
		inv := strings.TrimSpace(m.Invariant)
		if !m.Caught {
			gaps = append(gaps, fmt.Sprintf("mutation %q for invariant %q was not caught", m.ID, inv))
			continue
		}
		if inv != "" {
			covered[inv] = true
		}
	}
	for _, inv := range spec.Invariants {
		trimmed := strings.TrimSpace(inv)
		if trimmed != "" && !covered[trimmed] {
			gaps = append(gaps, fmt.Sprintf("invariant %q has no caught negative mutation", trimmed))
		}
	}
	return gaps
}

// DetectDrift compares current repository file hashes against the recorded VerificationSpec.
func DetectDrift(spec VerificationSpec, currentCommit string, currentHashes map[string]string) DriftReport {
	rep := DriftReport{
		SpecID:        spec.ID,
		CardID:        spec.CardID,
		SyncCommit:    spec.SyncCommit,
		CurrentCommit: currentCommit,
		MutationGaps:  ValidateMutations(spec),
	}
	files := append([]string(nil), spec.CoveredFiles...)
	sort.Strings(files)
	for _, f := range files {
		recorded, hasRec := spec.FileHashes[f]
		cur, exists := currentHashes[f]
		if !exists || strings.TrimSpace(cur) == "" {
			rep.MissingFiles = append(rep.MissingFiles, f)
			continue
		}
		if !hasRec || recorded != cur {
			rep.ChangedFiles = append(rep.ChangedFiles, f)
		}
	}
	rep.HasDrift = len(rep.ChangedFiles) > 0 || len(rep.MissingFiles) > 0 || len(rep.MutationGaps) > 0
	return rep
}

// ScaffoldVerificationSpec builds a normalized VerificationSpec with one default
// negative mutation template per invariant (Caught starts false until executed).
func ScaffoldVerificationSpec(id, cardID, title, engine, syncCommit string, coveredFiles []string, fileHashes map[string]string, invariants []string) (VerificationSpec, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return VerificationSpec{}, fmt.Errorf("formalspec: spec id is required")
	}
	if strings.TrimSpace(title) == "" {
		return VerificationSpec{}, fmt.Errorf("formalspec: spec title is required")
	}
	eng := strings.ToLower(strings.TrimSpace(engine))
	if eng == "" {
		eng = "spock"
	}
	files := make([]string, 0, len(coveredFiles))
	for _, f := range coveredFiles {
		if t := strings.TrimSpace(f); t != "" {
			files = append(files, t)
		}
	}
	sort.Strings(files)
	invs := make([]string, 0, len(invariants))
	muts := make([]MutationCheck, 0, len(invariants))
	for _, inv := range invariants {
		t := strings.TrimSpace(inv)
		if t == "" {
			continue
		}
		invs = append(invs, t)
		muts = append(muts, MutationCheck{
			ID:        "bug_" + sanitizeIdent(t),
			Invariant: t,
			Mutation:  "Invert guard protecting " + t,
			Caught:    false,
		})
	}
	hashes := make(map[string]string, len(fileHashes))
	for k, v := range fileHashes {
		hashes[k] = v
	}
	return VerificationSpec{
		ID:           id,
		CardID:       strings.TrimSpace(cardID),
		Title:        strings.TrimSpace(title),
		Engine:       eng,
		SyncCommit:   strings.TrimSpace(syncCommit),
		CoveredFiles: files,
		FileHashes:   hashes,
		Invariants:   invs,
		Mutations:    muts,
	}, nil
}

// RenderSpockVerificationStub emits a valid Spock skeleton bound to sync_commit and covered_files
// with negative mutation models matching each declared invariant.
func RenderSpockVerificationStub(spec VerificationSpec) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "// Verification Spec: %s (%s)\n", spec.ID, spec.Title)
	fmt.Fprintf(&sb, "// sync_commit: %s\n", spec.SyncCommit)
	fmt.Fprintf(&sb, "// covered_files: %s\n\n", strings.Join(spec.CoveredFiles, ", "))
	for _, inv := range spec.Invariants {
		fmt.Fprintf(&sb, "const BUG_%s: Bool;\n", strings.ToUpper(sanitizeIdent(inv)))
	}
	sb.WriteString("\nstruct State { ok: Bool }\n\nimpl State {\n")
	sb.WriteString("    action init() -> State { State { ok: true } }\n")
	sb.WriteString("    action next(self) -> State { self }\n")
	for _, inv := range spec.Invariants {
		ident := sanitizeIdent(inv)
		fmt.Fprintf(&sb, "    fn %s(self) -> Bool { self.ok && !BUG_%s }\n", ident, strings.ToUpper(ident))
	}
	sb.WriteString("}\n\nmodel safe_model {\n")
	for _, inv := range spec.Invariants {
		fmt.Fprintf(&sb, "    const BUG_%s = false;\n", strings.ToUpper(sanitizeIdent(inv)))
	}
	sb.WriteString("    init = State::init;\n    next = State::next;\n    invariants = [")
	idents := make([]string, 0, len(spec.Invariants))
	for _, inv := range spec.Invariants {
		idents = append(idents, "State::"+sanitizeIdent(inv))
	}
	sb.WriteString(strings.Join(idents, ", "))
	sb.WriteString("];\n}\n")
	for _, inv := range spec.Invariants {
		ident := sanitizeIdent(inv)
		fmt.Fprintf(&sb, "\nmodel bug_%s {\n    ..safe_model;\n    const BUG_%s = true;\n    expect = invariant(State::%s);\n}\n", ident, strings.ToUpper(ident), ident)
	}
	return sb.String()
}

func sanitizeIdent(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	s := strings.Trim(b.String(), "_")
	if s == "" {
		return "invariant"
	}
	return s
}
