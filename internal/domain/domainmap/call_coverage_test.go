package domainmap

import (
	"reflect"
	"testing"
)

func TestCallCoverageOf(t *testing.T) {
	cases := []struct {
		key      string
		lang     string
		mode     ExtractMode
		measured bool
		gaps     []CallKind
		noEdges  bool
	}{
		{ComputeScopeKey("/r/a", "go", ExtractModeSyntax), "go", ExtractModeSyntax, true, []CallKind{CallKindReceiver, CallKindFreeOrStatic}, true},
		{ComputeScopeKey("/r/a", "go", ExtractModeTypeCheck), "go", ExtractModeTypeCheck, true, nil, false},
		{ComputeScopeKey("/r/b", "ts", ExtractModeSyntax), "ts", ExtractModeSyntax, true, []CallKind{CallKindReceiver, CallKindFreeOrStatic}, false},
		{ComputeScopeKey("/r/c", "", ExtractModeSyntax), "", ExtractModeSyntax, false, nil, false},
		{ComputeScopeKey("/r/d", "cobol", ExtractModeSyntax), "cobol", ExtractModeSyntax, false, nil, false},
	}
	for _, c := range cases {
		f := CallCoverageOf(c.key)
		if f.Language != c.lang || f.Mode != c.mode || f.Measured != c.measured || !reflect.DeepEqual(f.Gaps, c.gaps) || f.NoCallEdges != c.noEdges {
			t.Errorf("%q: got %+v", c.key, f)
		}
	}
	if f := CallCoverageOf(ComputeScopeKey("/r/a", "go", ExtractModeSyntax)); f.Root != "/r/a" || len(f.Gaps) == 0 {
		t.Errorf("a Go scope in syntax mode must report a call gap: %+v", f)
	}
}
