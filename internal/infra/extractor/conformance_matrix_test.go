//go:build cgo

package extractor_test

import (
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ccKnownGaps is the pinned baseline: the cases a language does not meet today, each with the card
// that fixes it. Fixing a language means deleting its entries; the suite fails until it does.
var ccKnownGaps = map[string]map[ccCase]string{
	"python":     ccGapsAll(ccFixCard),
	"typescript": ccGapsAll(ccFixCard),
	"swift":      ccGapsAll(ccFixCard),
	"cpp":        ccGapsAll(ccFixCard),
	"csharp":     {ccReceiver: ccFixCard, ccUnresolved: ccFixCard},
	"c":          {ccFree: ccFixCard, ccUnresolved: ccFixCard},
	"rust":       ccGapsAll(ccNoCallsCard),
	"dart":       ccGapsAll(ccNoCallsCard),
	"go/syntax":  {ccReceiver: ccNoCallsCard, ccFree: ccNoCallsCard},
}

const (
	ccFixCard     = "CD-DOMAINMAP-CALL-TARGETS-PYTHON-TS-CSHARP-SWIFT-C"
	ccNoCallsCard = "CD-DOMAINMAP-RUST-DART-NO-CALL-EDGES"
)

func ccGapsAll(card string) map[ccCase]string {
	return map[ccCase]string{ccReceiver: card, ccFree: card, ccUnresolved: card}
}

func TestCrossFileContract_Matrix(t *testing.T) {
	var results []ccResult
	for _, lang := range ccLanguages() {
		for _, kase := range ccAllCases {
			fx, ok := lang.cases[kase]
			if !ok {
				continue
			}
			results = append(results, ccRun(t, lang, kase, fx))
		}
	}
	var table strings.Builder
	for _, r := range results {
		status := "PASS"
		if !r.pass {
			status = "FAIL " + r.why
		}
		table.WriteString("\n  " + r.language + " / " + string(r.kase) + ": " + status)
	}
	t.Logf("cross-file call contract matrix:%s", table.String())
	for _, v := range ccJudgeBaseline(results, ccKnownGaps) {
		t.Error(v)
	}
}

func TestCrossFileContract_BaselineFailsOnUnlistedFailureAndStaleGap(t *testing.T) {
	failing := []ccResult{{language: "lang", kase: ccReceiver, pass: false, why: "x"}}
	passing := []ccResult{{language: "lang", kase: ccReceiver, pass: true}}
	gap := map[string]map[ccCase]string{"lang": {ccReceiver: "CD-FIX"}}

	if v := ccJudgeBaseline(failing, nil); len(v) != 1 || !strings.Contains(v[0], "not in the known gaps") {
		t.Errorf("an unlisted failure must be a violation, got %v", v)
	}
	if v := ccJudgeBaseline(passing, gap); len(v) != 1 || !strings.Contains(v[0], "passes now") {
		t.Errorf("a stale listed gap must be a violation, got %v", v)
	}
	if v := ccJudgeBaseline(failing, gap); len(v) != 0 {
		t.Errorf("a listed failure is the baseline, got %v", v)
	}
	if v := ccJudgeBaseline(passing, nil); len(v) != 0 {
		t.Errorf("a pass with no listed gap is fine, got %v", v)
	}
}

func TestCrossFileContract_EveryGapNamesACard(t *testing.T) {
	for lang, cases := range ccKnownGaps {
		for kase, card := range cases {
			if !strings.HasPrefix(card, "CD-") {
				t.Errorf("%s/%s: the gap must name the card that fixes it, got %q", lang, kase, card)
			}
		}
	}
}

// The capability table the answers use must say what the suite measures: a kind is unresolved exactly
// when the language has a known gap for it, and does not apply when the language has no case for it.
func TestCrossFileContract_CapabilityTableMatchesTheMeasuredMatrix(t *testing.T) {
	for _, lang := range ccLanguages() {
		name, mode, _ := strings.Cut(lang.name, "/")
		capab, ok := domainmap.CallCapabilityFor(name, domainmap.ExtractMode(mode))
		if !ok {
			t.Errorf("%s: the capability table does not know this language", lang.name)
			continue
		}
		for kase, got := range map[ccCase]domainmap.CallResolution{ccReceiver: capab.Receiver, ccFree: capab.FreeOrStatic} {
			_, hasCase := lang.cases[kase]
			_, gap := ccKnownGaps[lang.name][kase]
			want := domainmap.CallResolved
			switch {
			case !hasCase:
				want = domainmap.CallNotApplicable
			case gap:
				want = domainmap.CallUnresolved
			}
			if got != want {
				t.Errorf("%s/%s: the capability table says %q, the matrix says %q", lang.name, kase, got, want)
			}
		}
		noEdges := ccKnownGaps[lang.name][ccReceiver] == ccNoCallsCard
		if capab.NoCallEdges != noEdges {
			t.Errorf("%s: NoCallEdges is %v in the capability table, the matrix says %v", lang.name, capab.NoCallEdges, noEdges)
		}
	}
}
