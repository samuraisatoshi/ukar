package docsummary

import (
	"errors"
	"slices"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// tolerantSrc is a source of 12 lines. Its last line is 12.
func tolerantSrc(t *testing.T) ds.Source {
	t.Helper()
	return fitSource(t, fitRef, fitDoc(12))
}

// tolerantWantBad checks a bad answer from fitParse: both sentinels, no verdict, no range and the wanted text.
func tolerantWantBad(t *testing.T, verdict ds.Verdict, reads []ds.Range, err error, want ...string) {
	t.Helper()
	if !errors.Is(err, ds.ErrModelFailed) || !errors.Is(err, errBadAnswer) || errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("error = %v, want ErrModelFailed and errBadAnswer and not ErrInvalid", err)
	}
	if verdict != "" || reads != nil {
		t.Fatalf("verdict %q, ranges %v: a bad answer gives no verdict and no range", verdict, fitPairs(reads))
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Fatalf("error %q does not say %q", err, w)
		}
	}
}

func TestFitParseNoDropsItsRanges(t *testing.T) {
	cases := []struct{ name, raw string }{
		{"one range", fitJSON("no", [2]int{1, 2})},
		{"three ranges", fitJSON("no", [2]int{1, 2}, [2]int{4, 5}, [2]int{7, 9})},
		{"a range that starts after the last line", fitJSON("no", [2]int{13, 40})},
		{"a range that ends after the last line", fitJSON("no", [2]int{5, 40})},
		{"start above end", fitJSON("no", [2]int{4, 2})},
		{"start zero", fitJSON("no", [2]int{0, 3})},
		{"start negative", fitJSON("no", [2]int{-1, 3})},
		{"a valid range and an invalid one", fitJSON("no", [2]int{1, 2}, [2]int{9, 3})},
		{"an empty list", fitJSON("no")},
		{"a missing list", `{"verdict":"no"}`},
		{"a null list", `{"verdict":"no","ranges":null}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			verdict, reads, err := fitParse(tolerantSrc(t), c.raw)
			if err != nil || verdict != ds.VerdictNo || len(reads) != 0 {
				t.Fatalf("verdict %q, ranges %v, error = %v: want no, no range and no error", verdict, fitPairs(reads), err)
			}
		})
	}
}

func TestFitParseNoStillNeedsAValidShape(t *testing.T) {
	answers := map[string]string{
		"unknown field":          `{"verdict":"no","why":"x"}`,
		"unknown field in range": `{"verdict":"no","ranges":[{"start":1,"end":2,"note":"x"}]}`,
		"text start in a range":  `{"verdict":"no","ranges":[{"start":"a","end":2}]}`,
		"text after the JSON":    fitJSON("no", [2]int{1, 2}) + " thanks",
	}
	for name, raw := range answers {
		t.Run(name, func(t *testing.T) {
			verdict, reads, err := fitParse(tolerantSrc(t), raw)
			tolerantWantBad(t, verdict, reads, err)
		})
	}
}

func TestFitParseCutsTheEndPastTheLastLine(t *testing.T) {
	cases := []struct {
		name    string
		verdict string
		in      [][2]int
		want    [][2]int
	}{
		{"end equal to the last line", "yes", [][2]int{{5, 12}}, [][2]int{{5, 12}}},
		{"end one after the last line", "yes", [][2]int{{5, 13}}, [][2]int{{5, 12}}},
		{"end far after the last line", "yes", [][2]int{{1, 400}}, [][2]int{{1, 12}}},
		{"start equal to the last line, end equal", "yes", [][2]int{{12, 12}}, [][2]int{{12, 12}}},
		{"start equal to the last line, end one after", "yes", [][2]int{{12, 13}}, [][2]int{{12, 12}}},
		{"start one before the last line, end one after", "yes", [][2]int{{11, 13}}, [][2]int{{11, 12}}},
		{"the whole document and one line more", "yes", [][2]int{{1, 13}}, [][2]int{{1, 12}}},
		{"only the last range is cut", "yes", [][2]int{{1, 2}, {3, 40}}, [][2]int{{1, 2}, {3, 12}}},
		{"a partial verdict", "partial", [][2]int{{10, 20}}, [][2]int{{10, 12}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			verdict, reads, err := fitParse(tolerantSrc(t), fitJSON(c.verdict, c.in...))
			if err != nil || string(verdict) != c.verdict || !slices.Equal(fitPairs(reads), c.want) {
				t.Fatalf("verdict %q, ranges %v, error = %v: want %s and %v", verdict, fitPairs(reads), err, c.verdict, c.want)
			}
		})
	}
}

func TestFitParseCutsOnTheLastLineOfATextWithABlankLastLine(t *testing.T) {
	// "a\nb\n\n" has 3 lines: the third is blank.
	src := fitSource(t, fitRef, "a\nb\n\n")
	_, reads, err := fitParse(src, fitJSON("yes", [2]int{3, 4}))
	if err != nil || !slices.Equal(fitPairs(reads), [][2]int{{3, 3}}) {
		t.Fatalf("ranges %v, error = %v: want 3-3", fitPairs(reads), err)
	}
	verdict, reads, err := fitParse(src, fitJSON("yes", [2]int{4, 4}))
	tolerantWantBad(t, verdict, reads, err, "4-4", "the document has 3 lines")
}

func TestFitParseStartAfterTheLastLineIsABadAnswer(t *testing.T) {
	cases := []struct {
		name string
		in   [][2]int
		want []string
	}{
		{"start one after the last line, end equal", [][2]int{{13, 13}}, []string{"range 1", "13-13"}},
		{"start one after the last line, end one after", [][2]int{{13, 14}}, []string{"range 1", "13-14"}},
		{"start far after the last line", [][2]int{{400, 500}}, []string{"400-500"}},
		{"the second range starts after the last line", [][2]int{{1, 2}, {13, 14}}, []string{"range 2", "13-14"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			verdict, reads, err := fitParse(tolerantSrc(t), fitJSON("yes", c.in...))
			tolerantWantBad(t, verdict, reads, err, append(c.want, "the document has 12 lines")...)
		})
	}
}

func TestFitParseStaysStrict(t *testing.T) {
	cases := []struct{ name, raw, want string }{
		{"yes with an empty list", fitJSON("yes"), "names no range"},
		{"partial with an empty list", fitJSON("partial"), "names no range"},
		{"yes with a missing list", `{"verdict":"yes"}`, "names no range"},
		{"partial with a null list", `{"verdict":"partial","ranges":null}`, "names no range"},
		{"start above end", fitJSON("yes", [2]int{4, 2}), "4-2"},
		{"start zero", fitJSON("yes", [2]int{0, 3}), "0-3"},
		{"start negative", fitJSON("yes", [2]int{-1, 3}), "-1-3"},
		{"start zero and end past the last line", fitJSON("yes", [2]int{0, 40}), "0-40"},
		{"start above end and past the last line", fitJSON("partial", [2]int{20, 15}), "20-15"},
		{"a bad second range", fitJSON("yes", [2]int{1, 2}, [2]int{4, 2}), "range 2"},
		{"a bad verdict word", fitJSON("maybe", [2]int{1, 2}), "not one of yes, partial, no"},
		{"an upper case verdict word", fitJSON("Yes", [2]int{1, 2}), "not one of yes, partial, no"},
		{"an empty verdict word", fitJSON("", [2]int{1, 2}), "not one of yes, partial, no"},
		{"an empty answer", "", "not one valid JSON value"},
		{"prose", "I think the answer is yes.", "not one valid JSON value"},
		{"an unknown field", `{"verdict":"yes","ranges":[{"start":1,"end":2}],"why":"x"}`, "unknown field"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			verdict, reads, err := fitParse(tolerantSrc(t), c.raw)
			tolerantWantBad(t, verdict, reads, err, c.want)
		})
	}
}

func TestFitHandlerNoWithRangesGivesNoAndNeedsOneCall(t *testing.T) {
	for name, raw := range map[string]string{
		"one range":    fitJSON("no", [2]int{1, 2}),
		"three ranges": fitJSON("no", [2]int{1, 2}, [2]int{4, 5}, [2]int{7, 9}),
		"bad ranges":   fitJSON("no", [2]int{4, 2}, [2]int{13, 20}),
	} {
		t.Run(name, func(t *testing.T) {
			rig := fitNewRig(t, fitOut(raw), fitOut(fitJSON("yes", [2]int{1, 2})))
			sum, err := rig.handle()
			if err != nil || len(rig.model.got) != 1 {
				t.Fatalf("error = %v, model calls %d: want no error and 1 call", err, len(rig.model.got))
			}
			if sum.Type() != ds.TypeFit || sum.Verdict() != ds.VerdictNo || len(sum.Reads()) != 0 || sum.Omitted() != 0 {
				t.Fatalf("type %q, verdict %q, ranges %v, omitted %d: want a fit answer, no, none and 0", sum.Type(), sum.Verdict(), fitPairs(sum.Reads()), sum.Omitted())
			}
		})
	}
}

func TestFitHandlerCutsAnEndPastTheLastLineWithOneCall(t *testing.T) {
	// The live miss: a range 74-75 in a document of 74 lines.
	rig := fitNewRig(t, fitOut(fitJSON("yes", [2]int{1, 10}, [2]int{20, 30}, [2]int{74, 75})), fitOut(fitJSON("no")))
	rig.src = fitSource(t, fitRef, fitDoc(74))
	sum, err := rig.handle()
	if err != nil || len(rig.model.got) != 1 {
		t.Fatalf("error = %v, model calls %d: want no error and 1 call", err, len(rig.model.got))
	}
	if got, want := fitPairs(sum.Reads()), [][2]int{{1, 10}, {20, 30}, {74, 74}}; sum.Verdict() != ds.VerdictYes || !slices.Equal(got, want) {
		t.Fatalf("verdict %q, ranges %v: want yes and %v", sum.Verdict(), got, want)
	}
}

func TestFitHandlerStartAfterTheLastLineStillGetsTheOneRetry(t *testing.T) {
	rig := fitBadRig(t, fitJSON("yes", [2]int{13, 14}))
	sum, err := rig.handle()
	fitWantModelFailed(t, rig, sum, err, "13-14", "the document has 12 lines")
}

func TestFitHandlerCapWorksOnTheCutRange(t *testing.T) {
	// The source has 100 lines. The ref of 50-100 adds 8 characters, and 50-1000 would add 9.
	for _, c := range []struct {
		name    string
		refLen  int
		wantErr bool
	}{
		{"the cut ref has 600 characters, 150 tokens", 592, false},
		{"the cut ref has 601 characters, 151 tokens", 593, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			rig := fitNewRig(t, fitOut(fitJSON("yes", [2]int{50, 1000})), fitOut(fitJSON("no")))
			rig.src = fitSource(t, fitRefOfLen(c.refLen), fitDoc(100))
			sum, err := rig.handle()
			if c.wantErr {
				fitWantInvalid(t, rig, err, 1, "the cap is 150 tokens")
				return
			}
			if err != nil || !slices.Equal(fitPairs(sum.Reads()), [][2]int{{50, 100}}) || sum.Omitted() != 0 || len(rig.model.got) != 1 {
				t.Fatalf("error = %v, ranges %v, omitted %d, model calls %d: want 50-100, 0 and 1 call", err, fitPairs(sum.Reads()), sum.Omitted(), len(rig.model.got))
			}
		})
	}
}

func TestFitHandlerOmittedCountUsesTheCutRanges(t *testing.T) {
	// 8 lines and a ref of 80 characters: each ref has 85 characters, so 6 refs fit the cap and 7 do not.
	in := [][2]int{{1, 2}, {2, 3}, {3, 4}, {4, 5}, {5, 6}, {6, 99}, {7, 8}, {8, 9}}
	rig := fitNewRig(t, fitOut(fitJSON("yes", in...)), fitOut(fitJSON("no")))
	rig.src = fitSource(t, fitRefOfLen(80), fitDoc(8))
	sum, err := rig.handle()
	want := [][2]int{{1, 2}, {2, 3}, {3, 4}, {4, 5}, {5, 6}, {6, 8}}
	if err != nil || !slices.Equal(fitPairs(sum.Reads()), want) || sum.Omitted() != 2 || len(rig.model.got) != 1 {
		t.Fatalf("error = %v, ranges %v, omitted %d, model calls %d: want %v, 2 and 1 call", err, fitPairs(sum.Reads()), sum.Omitted(), len(rig.model.got), want)
	}
}
