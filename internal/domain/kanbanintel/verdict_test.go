package kanbanintel

import "testing"

// TestParseVerdict_ParseFailureFlagged: unparseable model output is flagged as a
// parse failure (technical), distinct from a genuinely-scored low confidence
// (CD-775).
func TestParseVerdict_ParseFailureFlagged(t *testing.T) {
	v := parseVerdict("this is not json at all")
	if !v.ParseFailed {
		t.Error("ParseFailed = false, want true for unparseable output")
	}
	if v.Confidence != 0 {
		t.Errorf("Confidence = %v, want 0 on parse failure", v.Confidence)
	}
}

// TestParseVerdict_ValidParsed: well-formed JSON parses with ParseFailed=false.
func TestParseVerdict_ValidParsed(t *testing.T) {
	v := parseVerdict(`{"confidence":0.95,"issues":[]}`)
	if v.ParseFailed {
		t.Error("ParseFailed = true, want false for valid JSON")
	}
	if v.Confidence != 0.95 {
		t.Errorf("Confidence = %v, want 0.95", v.Confidence)
	}
}

// TestVerdict_Blocks: a blocking grooming-confidence gate is created ONLY for a
// parsed, genuinely-low confidence — never for a parse/transport failure (CD-775).
func TestVerdict_Blocks(t *testing.T) {
	cases := []struct {
		name string
		v    GroomingVerdict
		want bool
	}{
		{"parsed_low_confidence_blocks", GroomingVerdict{Confidence: 0.3}, true},
		{"parsed_high_confidence_passes", GroomingVerdict{Confidence: 0.95}, false},
		{"parse_failure_does_not_block", GroomingVerdict{Confidence: 0, ParseFailed: true}, false},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.v.Blocks(); got != tc.want {
				t.Errorf("Blocks() = %v, want %v (v=%+v)", got, tc.want, tc.v)
			}
		})
	}
}
