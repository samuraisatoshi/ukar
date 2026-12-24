package domainmap

import "testing"

func TestCallCapabilityFor_KnownLanguagesAndModes(t *testing.T) {
	cases := []struct {
		lang      string
		mode      ExtractMode
		wantGaps  int
		noEdges   bool
		wantKnown bool
	}{
		{"kotlin", "", 0, false, true},
		{"Kotlin", ExtractModeSyntax, 0, false, true},
		{"python", "", 2, false, true},
		{"JavaScript", "", 2, false, true}, // folded into typescript
		{"c#", "", 1, false, true},         // only the receiver kind is a gap
		{"c", "", 1, false, true},          // receiver does not apply
		{"c++", "", 2, false, true},
		{"rust", "", 2, true, true},
		{"go", ExtractModeSyntax, 2, true, true},
		{"go", "", 2, true, true},
		{"go", ExtractModeTypeCheck, 0, false, true},
		{"cobol", "", 0, false, false},
	}
	for _, c := range cases {
		cap, ok := CallCapabilityFor(c.lang, c.mode)
		if ok != c.wantKnown {
			t.Errorf("%s/%s: known=%v, want %v", c.lang, c.mode, ok, c.wantKnown)
			continue
		}
		if len(cap.Gaps()) != c.wantGaps || cap.NoCallEdges != c.noEdges {
			t.Errorf("%s/%s: gaps=%v noEdges=%v, want %d gaps and noEdges=%v", c.lang, c.mode, cap.Gaps(), cap.NoCallEdges, c.wantGaps, c.noEdges)
		}
	}
}

func TestCallCapability_NotApplicableIsNotAGap(t *testing.T) {
	c := CallCapability{Receiver: CallNotApplicable, FreeOrStatic: CallResolved}
	if len(c.Gaps()) != 0 {
		t.Errorf("a kind that does not apply must not be a gap, got %v", c.Gaps())
	}
}
