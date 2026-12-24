package domainmap

import "testing"

func TestComputeScopeKey_DeterministicAndDistinct(t *testing.T) {
	k1 := ComputeScopeKey("/repo/backend", "go", ExtractModeSyntax)
	k2 := ComputeScopeKey("/repo/backend", "go", ExtractModeSyntax)
	if k1 != k2 {
		t.Fatalf("same inputs must produce the same key: %q != %q", k1, k2)
	}

	cases := []struct {
		name           string
		root, language string
		mode           ExtractMode
	}{
		{"different root", "/repo/frontend", "go", ExtractModeSyntax},
		{"different language", "/repo/backend", "kotlin", ExtractModeSyntax},
		{"different mode", "/repo/backend", "go", ExtractModeTypeCheck},
		{"empty language (all languages)", "/repo/backend", "", ExtractModeSyntax},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ComputeScopeKey(c.root, c.language, c.mode); got == k1 {
				t.Errorf("expected a different key from base %q, got the same: %q", k1, got)
			}
		})
	}
}

func TestComputeScopeKey_RootNormalisation(t *testing.T) {
	a := ComputeScopeKey("./backend", "go", ExtractModeSyntax)
	b := ComputeScopeKey("backend", "go", ExtractModeSyntax)
	if a != b {
		t.Errorf("./backend and backend must normalise to the same key: %q != %q", a, b)
	}
}

func TestComputeScopeKey_EmptyRootAllowed(t *testing.T) {
	// Legacy/whole-workspace scope: root not yet resolved. Must not panic and
	// must still be deterministic.
	k1 := ComputeScopeKey("", "", ExtractModeSyntax)
	k2 := ComputeScopeKey("", "", ExtractModeSyntax)
	if k1 != k2 {
		t.Fatalf("empty root must still be deterministic: %q != %q", k1, k2)
	}
}
