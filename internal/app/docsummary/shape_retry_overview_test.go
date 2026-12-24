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

// overviewBadOut is prose, not JSON: a bad answer.
const overviewBadOut = "The document is about a tool."

// overviewThree is a reply with 3 sentences of n characters each.
func overviewThree(n int) string {
	return overviewJSON(overviewSentence(n, "a"), overviewSentence(n, "b"), overviewSentence(n, "c"))
}

// overviewWantBadTwice checks the error after two bad answers: both sentinels, the ref, the reason, 2 calls, no style check.
func overviewWantBadTwice(t *testing.T, rig *overviewRig, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatal("want an error")
	}
	if !errors.Is(err, ds.ErrModelFailed) || !errors.Is(err, errBadAnswer) || errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("error = %v, want ErrModelFailed and errBadAnswer and not ErrInvalid", err)
	}
	if !strings.Contains(err.Error(), overviewRef) || !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q must name the source %s and say %q", err, overviewRef, want)
	}
	if len(rig.model.got) != 2 || len(rig.style.texts) != 0 {
		t.Fatalf("model calls %d, style checks %d: want 2 and 0, never a third call", len(rig.model.got), len(rig.style.texts))
	}
}

func TestOverviewShapeRetryBadThenGood(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewReply{out: overviewBadOut}, overviewOK(), overviewOK())
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	if len(rig.model.got) != 2 || len(rig.style.texts) != 1 {
		t.Fatalf("model calls %d, style checks %d: want 2 and 1", len(rig.model.got), len(rig.style.texts))
	}
	first, again := rig.model.got[0], rig.model.got[1]
	if !strings.HasPrefix(again.Prompt(), first.Prompt()) || !strings.Contains(again.Prompt(), "Your last answer was not valid.") ||
		!strings.Contains(again.Prompt(), "not one valid JSON value") {
		t.Fatalf("the retry prompt must hold the first prompt and the reason, got %q", again.Prompt())
	}
	if !sameRequestParams(first, again) {
		t.Fatalf("the retry request changed more than the prompt: %+v and %+v", first, again)
	}
	if !slices.Equal(sum.Sentences(), overviewClean) || sum.Style() != (ds.Style{OK: true}) || sum.Omitted() != 0 {
		t.Fatalf("answer = %v, style = %+v, omitted = %d: want the second answer, ok and 0", sum.Sentences(), sum.Style(), sum.Omitted())
	}
}

func TestOverviewShapeRetryEveryBadAnswerGetsOneRetry(t *testing.T) {
	cases := []struct{ name, out, want string }{
		{"empty", "", "the model answer is empty"},
		{"blank", " \n\t", "the model answer is empty"},
		{"not json", overviewBadOut, "not one valid JSON value"},
		{"unknown field", `{"sentences":["a.","b.","c."],"when_to_read":"w","extra":1}`, "unknown field"},
		{"trailing data", overviewJSON(overviewClean...) + " thanks", "data after the first JSON value"},
		{"two sentences", overviewJSON(overviewClean[0], overviewClean[1]), "2 sentences"},
		{"six sentences", overviewJSON("A.", "B.", "C.", "D.", "E.", "F."), "6 sentences"},
		{"empty sentence", overviewJSON(overviewClean[0], "  ", overviewClean[2]), "sentence 2 of the answer is empty"},
		{"empty when line", `{"sentences":["a.","b.","c."],"when_to_read":" "}`, "when_to_read line"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rig := overviewNewRig(t, nil, overviewReply{out: c.out}, overviewOK(), overviewOK())
			sum, err := rig.handle()
			if err != nil || len(rig.model.got) != 2 || !slices.Equal(sum.Sentences(), overviewClean) {
				t.Fatalf("error = %v, model calls %d, sentences %v: want the second answer with 2 calls", err, len(rig.model.got), sum.Sentences())
			}
			if p := rig.model.got[1].Prompt(); !strings.Contains(p, c.want) {
				t.Fatalf("the retry prompt %q does not hold the reason %q", p, c.want)
			}
		})
	}
}

func TestOverviewShapeRetryTwoBadAnswersFailWithTheSecondError(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewReply{out: overviewBadOut},
		overviewReply{out: overviewJSON(overviewClean[0], overviewClean[1])}, overviewOK())
	_, err := rig.handle()
	overviewWantBadTwice(t, rig, err, "2 sentences")
	if strings.Contains(err.Error(), "not one valid JSON value") {
		t.Fatalf("error %q holds the reason of the first answer, want the second", err)
	}
}

func TestOverviewShapeRetryTwoEmptyAnswersFail(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewReply{out: ""}, overviewReply{out: " "}, overviewOK())
	_, err := rig.handle()
	overviewWantBadTwice(t, rig, err, "empty")
}

func TestOverviewShapeRetryThenStyleViolationKeepsTheAnswerAndTheCount(t *testing.T) {
	rig := overviewNewRig(t, []ds.StyleReport{overviewViolation(2, "ex a", "ex b")},
		overviewReply{out: overviewBadOut}, overviewReply{out: overviewJSON(overviewAlt...)}, overviewOK())
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	if len(rig.model.got) != 2 || len(rig.style.texts) != 1 {
		t.Fatalf("model calls %d, style checks %d: want 2 and 1, never a third call", len(rig.model.got), len(rig.style.texts))
	}
	if st := sum.Style(); st != (ds.Style{OK: false, Violations: 2}) || !slices.Equal(sum.Sentences(), overviewAlt) {
		t.Fatalf("style = %+v, sentences = %v: want not ok with 2 violations and the second answer", st, sum.Sentences())
	}
	if p := rig.model.got[1].Prompt(); strings.Contains(p, "broke the style rule") || strings.Contains(p, "ex a") {
		t.Fatalf("the second prompt %q is a shape retry and holds no style note", p)
	}
}

func TestOverviewStyleViolationThenBadAnswerFailsWithTwoCalls(t *testing.T) {
	rig := overviewNewRig(t, []ds.StyleReport{overviewViolation(1, "ex")}, overviewOK(), overviewReply{out: overviewBadOut}, overviewOK())
	_, err := rig.handle()
	if !errors.Is(err, ds.ErrModelFailed) || !errors.Is(err, errBadAnswer) || !strings.Contains(err.Error(), overviewRef) {
		t.Fatalf("error = %v, want ErrModelFailed, errBadAnswer and the source ref", err)
	}
	if len(rig.model.got) != 2 || len(rig.style.texts) != 1 {
		t.Fatalf("model calls %d, style checks %d: want 2 and 1, no shape retry after a style retry", len(rig.model.got), len(rig.style.texts))
	}
	if p := rig.model.got[1].Prompt(); !strings.Contains(p, "broke the style rule") || strings.Contains(p, "Your last answer was not valid.") {
		t.Fatalf("the second prompt %q must be the style retry", p)
	}
}

func TestOverviewModelCallErrorGetsNoRetry(t *testing.T) {
	cause := errors.New("connection reset")
	for name, callErr := range map[string]error{"plain cause": cause, "ErrModelFailed cause": fmt.Errorf("%w: %w", ds.ErrModelFailed, cause)} {
		t.Run(name, func(t *testing.T) {
			rig := overviewNewRig(t, nil, overviewReply{err: callErr}, overviewOK())
			_, err := rig.handle()
			if !errors.Is(err, cause) || errors.Is(err, errBadAnswer) || !strings.Contains(err.Error(), overviewRef) {
				t.Fatalf("error = %v, want the cause, the source ref and no bad answer mark", err)
			}
			if len(rig.model.got) != 1 || len(rig.style.texts) != 0 {
				t.Fatalf("model calls %d, style checks %d: want 1 and 0", len(rig.model.got), len(rig.style.texts))
			}
		})
	}
}

func TestOverviewShapeRetryModelCallErrorIsAnError(t *testing.T) {
	cause := errors.New("connection reset")
	rig := overviewNewRig(t, nil, overviewReply{out: overviewBadOut}, overviewReply{err: cause}, overviewOK())
	sum, err := rig.handle()
	if !errors.Is(err, cause) || errors.Is(err, errBadAnswer) || sum.Type() != "" || len(rig.model.got) != 2 {
		t.Fatalf("answer %q, error = %v, model calls %d: want no answer, the cause and 2 calls", sum.Type(), err, len(rig.model.got))
	}
}

func TestOverviewCapFailureGetsNoRetry(t *testing.T) {
	for name, out := range map[string]string{"151 tokens": overviewThree(189), "the minimum is over the cap": overviewThree(220)} {
		t.Run(name, func(t *testing.T) {
			rig := overviewNewRig(t, nil, overviewReply{out: out}, overviewOK())
			_, err := rig.handle()
			if !errors.Is(err, ds.ErrModelFailed) || errors.Is(err, errBadAnswer) || errors.Is(err, ds.ErrInvalid) {
				t.Fatalf("error = %v, want ErrModelFailed and no bad answer mark", err)
			}
			if len(rig.model.got) != 1 || len(rig.style.texts) != 0 {
				t.Fatalf("model calls %d, style checks %d: want 1 and 0", len(rig.model.got), len(rig.style.texts))
			}
		})
	}
}

func TestOverviewShapeRetryThenCapFailureIsAnErrorWithTwoCalls(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewReply{out: overviewBadOut}, overviewReply{out: overviewThree(220)}, overviewOK())
	_, err := rig.handle()
	if !errors.Is(err, ds.ErrModelFailed) || errors.Is(err, errBadAnswer) || len(rig.model.got) != 2 {
		t.Fatalf("error = %v, model calls %d: want ErrModelFailed, no bad answer mark and 2 calls", err, len(rig.model.got))
	}
}

func TestOverviewShapeRetryOmittedBelongsToTheFinalAnswer(t *testing.T) {
	long := overviewLong()
	rig := overviewNewRig(t, nil, overviewReply{out: overviewBadOut}, overviewReply{out: overviewJSON(long...)}, overviewOK())
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	if len(rig.model.got) != 2 || sum.Omitted() != 2 || !slices.Equal(sum.Sentences(), long[:3]) {
		t.Fatalf("model calls %d, omitted %d, sentences %d: want 2, 2 and the first 3", len(rig.model.got), sum.Omitted(), len(sum.Sentences()))
	}
}

func TestOverviewShapeRetryKeepsTheFirstPromptAndTheVersion(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewReply{out: overviewBadOut}, overviewOK())
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	system, user := overviewPrompt(rig.src)
	first := rig.model.got[0]
	if first.System() != system || first.Prompt() != user || strings.Contains(first.Prompt(), "not valid") {
		t.Fatal("the first request must carry the unchanged overview prompt")
	}
	if OverviewPromptVersion != "v1" || sum.Meta().PromptVersion != "v1" {
		t.Fatalf("prompt version %q, meta %q: want v1", OverviewPromptVersion, sum.Meta().PromptVersion)
	}
}

func TestOverviewShapeRetryCutsALongReason(t *testing.T) {
	long := `{"sentences":["a.","b.","c."],"when_to_read":"w","` + strings.Repeat("x", 500) + `":1}`
	rig := overviewNewRig(t, nil, overviewReply{out: long}, overviewOK())
	if _, err := rig.handle(); err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCountInString(reasonOf(t, rig.model.got[1].Prompt())); n != shapeReasonMax {
		t.Fatalf("the reason in the retry prompt has %d characters, want %d", n, shapeReasonMax)
	}
}
