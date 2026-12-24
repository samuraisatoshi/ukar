package docsummary

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// fitBadRig scripts the same bad answer twice. A valid third answer waits for a wrong third call.
func fitBadRig(t *testing.T, out string) *fitRig {
	t.Helper()
	return fitNewRig(t, fitOut(out), fitOut(out), fitOut(fitJSON("no")))
}

func TestFitShapeRetryBadThenGood(t *testing.T) {
	rig := fitNewRig(t, fitOut("yes"), fitOut(fitJSON("yes", [2]int{2, 4})), fitOut(fitJSON("no")))
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	if len(rig.model.got) != 2 {
		t.Fatalf("model calls = %d, want 2", len(rig.model.got))
	}
	first, again := rig.model.got[0], rig.model.got[1]
	if !strings.HasPrefix(again.Prompt(), first.Prompt()) || !strings.Contains(again.Prompt(), "Your last answer was not valid.") ||
		!strings.Contains(again.Prompt(), "not one valid JSON value") {
		t.Fatalf("the retry prompt must hold the first prompt and the reason, got %q", again.Prompt())
	}
	if !sameRequestParams(first, again) {
		t.Fatalf("the retry request changed more than the prompt: %+v and %+v", first, again)
	}
	if sum.Verdict() != ds.VerdictYes || !slices.Equal(fitPairs(sum.Reads()), [][2]int{{2, 4}}) || sum.Omitted() != 0 {
		t.Fatalf("verdict %q, ranges %v, omitted %d: want the second answer, yes and 2-4", sum.Verdict(), fitPairs(sum.Reads()), sum.Omitted())
	}
}

func TestFitShapeRetryEveryBadAnswerGetsOneRetry(t *testing.T) {
	cases := []struct{ name, out, want string }{
		{"empty", "", "the model answer is empty"},
		{"prose", "I think the answer is yes.", "not one valid JSON value"},
		{"unknown field", `{"verdict":"yes","ranges":[{"start":1,"end":2}],"why":"x"}`, "unknown field"},
		{"bad verdict word", fitJSON("maybe", [2]int{1, 2}), "not one of yes, partial, no"},
		{"range that starts after the last line", fitJSON("yes", [2]int{13, 14}), "the document has 12 lines"},
		{"range that NewRange refuses", fitJSON("yes", [2]int{4, 2}), "4-2"},
		{"yes without ranges", fitJSON("yes"), "names no range"},
		{"partial without ranges", fitJSON("partial"), "names no range"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rig := fitNewRig(t, fitOut(c.out), fitOut(fitJSON("partial", [2]int{1, 3})), fitOut(fitJSON("no")))
			sum, err := rig.handle()
			if err != nil || len(rig.model.got) != 2 {
				t.Fatalf("error = %v, model calls %d: want the second answer with 2 calls", err, len(rig.model.got))
			}
			if sum.Verdict() != ds.VerdictPartial || !slices.Equal(fitPairs(sum.Reads()), [][2]int{{1, 3}}) {
				t.Fatalf("verdict %q, ranges %v: want partial and 1-3", sum.Verdict(), fitPairs(sum.Reads()))
			}
			if p := rig.model.got[1].Prompt(); !strings.Contains(p, c.want) {
				t.Fatalf("the retry prompt %q does not hold the reason %q", p, c.want)
			}
		})
	}
}

func TestFitShapeRetryTwoBadAnswersFailWithTheSecondError(t *testing.T) {
	rig := fitNewRig(t, fitOut("prose"), fitOut(fitJSON("yes", [2]int{13, 14})), fitOut(fitJSON("no")))
	sum, err := rig.handle()
	fitWantModelFailed(t, rig, sum, err, "13-14", "the document has 12 lines")
	if strings.Contains(err.Error(), "not one valid JSON value") {
		t.Fatalf("error %q holds the reason of the first answer, want the second", err)
	}
}

func TestFitShapeRetryStartAfterTheLastLineThenValidRange(t *testing.T) {
	rig := fitNewRig(t, fitOut(fitJSON("yes", [2]int{13, 14})), fitOut(fitJSON("yes", [2]int{5, 12})), fitOut(fitJSON("no")))
	sum, err := rig.handle()
	if err != nil || len(rig.model.got) != 2 {
		t.Fatalf("error = %v, model calls %d: want the valid answer with 2 calls", err, len(rig.model.got))
	}
	if got := fitPairs(sum.Reads()); !slices.Equal(got, [][2]int{{5, 12}}) {
		t.Fatalf("ranges %v, want 5-12 from the second answer", got)
	}
	if p := rig.model.got[1].Prompt(); !strings.Contains(p, "13-14") {
		t.Fatalf("the retry prompt %q must name the range that starts after the last line", p)
	}
}

func TestFitModelCallErrorGetsNoRetry(t *testing.T) {
	cause := errors.New("connection refused")
	for name, callErr := range map[string]error{"plain cause": cause, "ErrModelFailed cause": fmt.Errorf("%w: %w", ds.ErrModelFailed, cause)} {
		t.Run(name, func(t *testing.T) {
			rig := fitNewRig(t, fitReply{err: callErr}, fitOut(fitJSON("no")))
			sum, err := rig.handle()
			if !errors.Is(err, cause) || errors.Is(err, errBadAnswer) || sum.Type() != "" || len(rig.model.got) != 1 {
				t.Fatalf("answer %q, error = %v, model calls %d: want no answer, the cause, no bad answer mark and 1 call", sum.Type(), err, len(rig.model.got))
			}
		})
	}
}

func TestFitShapeRetryModelCallErrorIsAnError(t *testing.T) {
	cause := errors.New("connection refused")
	rig := fitNewRig(t, fitOut("prose"), fitReply{err: cause}, fitOut(fitJSON("no")))
	sum, err := rig.handle()
	if !errors.Is(err, cause) || errors.Is(err, errBadAnswer) || sum.Type() != "" || len(rig.model.got) != 2 {
		t.Fatalf("answer %q, error = %v, model calls %d: want no answer, the cause and 2 calls", sum.Type(), err, len(rig.model.got))
	}
}

func TestFitCapFailureGetsNoRetry(t *testing.T) {
	// One range ref of 601 characters is 151 tokens. The source causes it, so a retry cannot fix it.
	rig := fitNewRig(t, fitOut(fitJSON("yes", fitChain(1)...)), fitOut(fitJSON("no")))
	rig.src = fitSource(t, fitRefOfLen(596), fitDoc(12))
	_, err := rig.handle()
	fitWantInvalid(t, rig, err, 1, "the cap is 150 tokens")
	if errors.Is(err, errBadAnswer) {
		t.Fatalf("error %v must not carry the bad answer mark", err)
	}
}

func TestFitShapeRetryOmittedBelongsToTheFinalAnswer(t *testing.T) {
	rig := fitNewRig(t, fitOut("prose"), fitOut(fitJSON("yes", fitChain(8)...)), fitOut(fitJSON("no")))
	rig.src = fitSource(t, fitRefOfLen(80), fitDoc(12))
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	if len(rig.model.got) != 2 || !slices.Equal(fitPairs(sum.Reads()), fitChain(6)) || sum.Omitted() != 2 {
		t.Fatalf("model calls %d, ranges %v, omitted %d: want 2, the first 6 and 2", len(rig.model.got), fitPairs(sum.Reads()), sum.Omitted())
	}
}

func TestFitShapeRetryKeepsTheFirstPromptAndTheVersion(t *testing.T) {
	rig := fitNewRig(t, fitOut("prose"), fitOut(fitJSON("no")))
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	system, user := fitPrompt(rig.src, fitNeed(t))
	first := rig.model.got[0]
	if first.System() != system || first.Prompt() != user || strings.Contains(first.Prompt(), "not valid") {
		t.Fatal("the first request must carry the unchanged fit prompt")
	}
	if FitPromptVersion != "v1" || sum.Meta().PromptVersion != "v1" {
		t.Fatalf("prompt version %q, meta %q: want v1", FitPromptVersion, sum.Meta().PromptVersion)
	}
}

func TestFitShapeRetryCutsALongReason(t *testing.T) {
	long := `{"verdict":"yes","ranges":[{"start":1,"end":2}],"` + strings.Repeat("x", 500) + `":1}`
	rig := fitNewRig(t, fitOut(long), fitOut(fitJSON("no")))
	if _, err := rig.handle(); err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCountInString(reasonOf(t, rig.model.got[1].Prompt())); n != shapeReasonMax {
		t.Fatalf("the reason in the retry prompt has %d characters, want %d", n, shapeReasonMax)
	}
}
