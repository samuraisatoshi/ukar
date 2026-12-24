package docsummary

import (
	"encoding/json"
	"strings"
	"testing"
)

// The omitted count is on the wire for the three types, and only when it is above zero.

func TestGoldenOverviewOmitted(t *testing.T) {
	s, err := NewOverview(goldMeta(t, "m", "v1"), []string{"a", "b", "c"}, "w", Style{OK: true}, Grounding{OK: true})
	if err != nil {
		t.Fatal(err)
	}
	o, err := s.WithOmitted(2)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, o, `{"type":"overview","source_ref":"`+goldRef+`","source_hash":"`+abcHash+`","model":"m","prompt_version":"v1","text":["a","b","c"],"when_to_read":"w",`+
		`"ste":{"ok":true,"violations":0},"grounded":{"ok":true,"missing":[]},"omitted":2,`+notice+`}`)
}

func TestGoldenFitOmitted(t *testing.T) {
	need, _ := NewNeed("find the cache rules")
	s, err := NewFit(goldMeta(t, "m", "v1"), need, VerdictPartial, []Range{mustRange(t, 3, 12)}, Style{OK: true}, Grounding{OK: true})
	if err != nil {
		t.Fatal(err)
	}
	o, err := s.WithOmitted(4)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, o, `{"type":"fit","source_ref":"`+goldRef+`","source_hash":"`+abcHash+`","model":"m","prompt_version":"v1","need":"find the cache rules",`+
		`"verdict":"partial","read":[{"start":3,"end":12,"ref":"`+goldRef+`#L3-12"}],"ste":{"ok":true,"violations":0},"grounded":{"ok":true,"missing":[]},"omitted":4,`+notice+`}`)
}

// A zero count writes no field, so the goldens of an uncut answer stay the same.
func TestOmittedZeroWritesNoField(t *testing.T) {
	s, err := NewOverview(goldMeta(t, "m", "v1"), []string{"a", "b", "c"}, "w", Style{OK: true}, Grounding{OK: true})
	if err != nil {
		t.Fatal(err)
	}
	z, err := s.WithOmitted(0)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(z)
	if strings.Contains(string(raw), "omitted") {
		t.Fatalf("a zero count writes no omitted field: %s", raw)
	}
}
