package docsummary

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// overviewAlt is a second valid answer, so that a test can tell the two answers apart.
var overviewAlt = []string{"The tool reads a file.", "It writes a report.", "It keeps one log."}

// overviewWantModelFailed checks the error of an unusable answer: ErrModelFailed, the ref, the model calls and no style check.
func overviewWantModelFailed(t *testing.T, rig *overviewRig, err error, calls int) {
	t.Helper()
	if err == nil {
		t.Fatal("want an error")
	}
	if !errors.Is(err, ds.ErrModelFailed) || errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("error = %v, want ErrModelFailed and not ErrInvalid", err)
	}
	if !strings.Contains(err.Error(), overviewRef) {
		t.Fatalf("error %q does not name the source %s", err, overviewRef)
	}
	if len(rig.model.got) != calls || len(rig.style.texts) != 0 {
		t.Fatalf("model calls %d, style checks %d: want %d and 0", len(rig.model.got), len(rig.style.texts), calls)
	}
}

func TestNewOverviewHandlerRejectsNilPorts(t *testing.T) {
	model, style := &overviewStubModel{name: "m"}, &overviewStubStyle{}
	cases := []struct {
		name  string
		model ds.SummaryModel
		style ds.StyleChecker
		want  string
	}{
		{"nil model", nil, style, "model is nil"},
		{"nil style", model, nil, "style checker is nil"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, err := NewOverviewHandler(c.model, c.style)
			if h != nil || !errors.Is(err, ds.ErrInvalid) || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("NewOverviewHandler = %v, %v: want nil and ErrInvalid that says %q", h, err, c.want)
			}
		})
	}
}

func TestOverviewHandlerTypeAndIdentity(t *testing.T) {
	rig := overviewNewRig(t, nil)
	var _ Handler = rig.h
	var identity IdentityFunc = rig.h.Identity
	model, version := identity(overviewReq())
	if rig.h.Type() != ds.TypeOverview || model != overviewModelName || version != "v1" {
		t.Fatalf("type %q, identity (%q, %q): want overview, (%q, v1)", rig.h.Type(), model, version, overviewModelName)
	}
}

func TestOverviewHandlerUnbuiltHandlerFailsWithoutPanic(t *testing.T) {
	for name, h := range map[string]*OverviewHandler{"zero value": {}, "nil": nil} {
		t.Run(name, func(t *testing.T) {
			if model, version := h.Identity(Request{}); model != "" || version != "v1" {
				t.Fatalf("Identity = (%q, %q), want (empty, v1)", model, version)
			}
			_, err := h.Handle(context.Background(), overviewSource(t, overviewText), overviewReq())
			if !errors.Is(err, ds.ErrInvalid) {
				t.Fatalf("Handle error = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestOverviewHandlerPassesOnTheFirstAnswer(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewOK())
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	if len(rig.model.got) != 1 || len(rig.style.texts) != 1 {
		t.Fatalf("model calls %d, style checks %d: want 1 and 1", len(rig.model.got), len(rig.style.texts))
	}
	if sum.Type() != ds.TypeOverview || !slices.Equal(sum.Sentences(), overviewClean) || sum.WhenToRead() != overviewWhen {
		t.Fatalf("answer = %v, %q", sum.Sentences(), sum.WhenToRead())
	}
	if st := sum.Style(); st != (ds.Style{OK: true}) {
		t.Fatalf("style = %+v, want ok", st)
	}
	if g := sum.Grounding(); !g.OK || sum.Omitted() != 0 {
		t.Fatalf("grounding = %+v, omitted = %d: want ok and 0", g, sum.Omitted())
	}
	if want := strings.Join(overviewClean, " ") + " " + overviewWhen; rig.style.texts[0] != want {
		t.Fatalf("style text = %q, want %q", rig.style.texts[0], want)
	}
}

func TestOverviewHandlerRetriesOnceThenPasses(t *testing.T) {
	bad := "It writes a report for each run and it keeps one log."
	rig := overviewNewRig(t, []ds.StyleReport{overviewViolation(1, bad), {}},
		overviewReply{out: overviewJSON(overviewClean[0], overviewClean[1], bad)},
		overviewReply{out: overviewJSON(overviewAlt...)},
		overviewOK())
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	if len(rig.model.got) != 2 || len(rig.style.texts) != 2 {
		t.Fatalf("model calls %d, style checks %d: want 2 and 2", len(rig.model.got), len(rig.style.texts))
	}
	first, again := rig.model.got[0], rig.model.got[1]
	if !strings.Contains(again.Prompt(), bad) || !strings.HasPrefix(again.Prompt(), first.Prompt()) {
		t.Fatalf("the retry prompt must hold the first prompt and the violating sentence, got %q", again.Prompt())
	}
	if again.System() != first.System() || again.Temperature() != first.Temperature() || again.TopP() != first.TopP() ||
		again.TopK() != first.TopK() || again.Seed() != first.Seed() || again.MaxTokens() != first.MaxTokens() {
		t.Fatalf("the retry request changed: %+v", again)
	}
	if !slices.Equal(sum.Sentences(), overviewAlt) || sum.Style() != (ds.Style{OK: true}) {
		t.Fatalf("answer = %v, style = %+v: want the second answer and ok", sum.Sentences(), sum.Style())
	}
}

func TestOverviewHandlerRetriesOnceThenReportsTheStyleFailure(t *testing.T) {
	rig := overviewNewRig(t, []ds.StyleReport{overviewViolation(3, "ex a", "ex b"), overviewViolation(2, "ex c")},
		overviewOK(), overviewReply{out: overviewJSON(overviewAlt...)}, overviewOK())
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	if len(rig.model.got) != 2 || len(rig.style.texts) != 2 {
		t.Fatalf("model calls %d, style checks %d: want 2 and 2, never a third call", len(rig.model.got), len(rig.style.texts))
	}
	if st := sum.Style(); st != (ds.Style{OK: false, Violations: 2}) {
		t.Fatalf("style = %+v, want the count of the second answer: 2", st)
	}
	if !slices.Equal(sum.Sentences(), overviewAlt) {
		t.Fatalf("sentences = %v, want the second answer", sum.Sentences())
	}
}

func TestOverviewHandlerRetryModelErrorIsAnError(t *testing.T) {
	rig := overviewNewRig(t, []ds.StyleReport{overviewViolation(1, "ex")},
		overviewOK(), overviewReply{err: fmt.Errorf("%w: down", ds.ErrModelFailed)})
	sum, err := rig.handle()
	if !errors.Is(err, ds.ErrModelFailed) || !strings.Contains(err.Error(), overviewRef) || sum.Type() != "" {
		t.Fatalf("answer %q, error = %v: want no fallback to the first answer and ErrModelFailed", sum.Type(), err)
	}
	if len(rig.model.got) != 2 {
		t.Fatalf("model calls %d, want 2", len(rig.model.got))
	}
}

func TestOverviewHandlerRetryMalformedAnswerIsAnError(t *testing.T) {
	rig := overviewNewRig(t, []ds.StyleReport{overviewViolation(1, "ex")}, overviewOK(), overviewReply{out: "sorry"}, overviewOK())
	if _, err := rig.handle(); !errors.Is(err, ds.ErrModelFailed) || len(rig.model.got) != 2 {
		t.Fatalf("error = %v, model calls %d: want ErrModelFailed and 2", err, len(rig.model.got))
	}
}

func TestOverviewHandlerFlagsAnInventedIdentifier(t *testing.T) {
	invented := "The tool calls foo_bar_baz for each run."
	rig := overviewNewRig(t, nil, overviewReply{out: overviewJSON(overviewClean[0], invented, overviewClean[2])})
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	if g := sum.Grounding(); g.OK || !slices.Equal(g.Missing, []string{"foo_bar_baz"}) {
		t.Fatalf("grounding = %+v, want not ok with foo_bar_baz missing", g)
	}
}

func TestOverviewHandlerGroundingIsCleanForAKnownIdentifier(t *testing.T) {
	invented := "The tool calls foo_bar_baz for each run."
	rig := overviewNewRig(t, nil, overviewReply{out: overviewJSON(overviewClean[0], invented, overviewClean[2])})
	rig.src = overviewSource(t, overviewText+"The function foo_bar_baz reads files.\n")
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	if g := sum.Grounding(); !g.OK || len(g.Missing) != 0 {
		t.Fatalf("grounding = %+v, want ok", g)
	}
}

func TestOverviewHandlerHyphenWordIsNotFlagged(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewReply{out: overviewJSON(overviewClean[0], "The tool has a well-known default.", overviewClean[2])})
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	if g := sum.Grounding(); !g.OK {
		t.Fatalf("grounding = %+v, want ok: a hyphen word is not an item", g)
	}
}

func TestOverviewHandlerGroundingChecksTheFinalKeptText(t *testing.T) {
	last := overviewSentence(120, "e") + " foo_bar_baz."
	rig := overviewNewRig(t, nil, overviewReply{out: overviewJSON(append(overviewLong()[:4], last)...)})
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	if g := sum.Grounding(); !g.OK || sum.Omitted() != 2 {
		t.Fatalf("grounding = %+v, omitted = %d: want ok and 2, the cap dropped the invented id", g, sum.Omitted())
	}
}

func TestOverviewHandlerCapDropsTheTrailingSentences(t *testing.T) {
	long := overviewLong()
	rig := overviewNewRig(t, nil, overviewReply{out: overviewJSON(long...)})
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sum.Sentences(), long[:3]) || sum.Omitted() != 2 {
		t.Fatalf("sentences %d, omitted %d: want the first 3 and 2", len(sum.Sentences()), sum.Omitted())
	}
	// The style check runs after the cap, on the kept text only.
	if want := strings.Join(long[:3], " ") + " " + overviewWhen; rig.style.texts[0] != want {
		t.Fatalf("style text = %q, want %q", rig.style.texts[0], want)
	}
}

func TestOverviewHandlerCapBoundary(t *testing.T) {
	three := func(n int) overviewReply {
		return overviewReply{out: overviewJSON(overviewSentence(n, "a"), overviewSentence(n, "b"), overviewSentence(n, "c"))}
	}
	// 3 sentences of 188 characters, a space each and the when line: 600 characters, 150 tokens.
	rig := overviewNewRig(t, nil, three(188))
	sum, err := rig.handle()
	if err != nil || sum.Omitted() != 0 {
		t.Fatalf("error = %v, omitted = %d: want exactly the cap to pass with 0 omitted", err, sum.Omitted())
	}
	// One more character in each sentence makes 603 characters, 151 tokens, and 3 is the minimum.
	rig = overviewNewRig(t, nil, three(189))
	_, err = rig.handle()
	overviewWantModelFailed(t, rig, err, 1)
	if !strings.Contains(err.Error(), "151 tokens") {
		t.Fatalf("error %q does not say the size", err)
	}
}

func TestOverviewHandlerCapCannotBeMetWithTheMinimum(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewReply{out: overviewJSON(overviewSentence(220, "a"), overviewSentence(220, "b"), overviewSentence(220, "c"))})
	_, err := rig.handle()
	overviewWantModelFailed(t, rig, err, 1)
	if !strings.Contains(err.Error(), "the cap is 150 tokens") {
		t.Fatalf("error %q does not name the cap", err)
	}
}

func TestOverviewHandlerOmittedBelongsToTheFinalAnswer(t *testing.T) {
	rig := overviewNewRig(t, []ds.StyleReport{overviewViolation(1, "aaa"), {}},
		overviewReply{out: overviewJSON(overviewLong()...)}, overviewOK())
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	if len(rig.model.got) != 2 || sum.Omitted() != 0 || !slices.Equal(sum.Sentences(), overviewClean) {
		t.Fatalf("model calls %d, omitted %d, sentences %v: want 2, 0 and the second answer", len(rig.model.got), sum.Omitted(), sum.Sentences())
	}
}

func TestOverviewHandlerModelErrorKeepsTheCauseAndNamesTheSource(t *testing.T) {
	cause := errors.New("connection reset")
	rig := overviewNewRig(t, nil, overviewReply{err: fmt.Errorf("%w: %w", ds.ErrModelFailed, cause)})
	_, err := rig.handle()
	if !errors.Is(err, ds.ErrModelFailed) || !errors.Is(err, cause) || !strings.Contains(err.Error(), overviewRef) {
		t.Fatalf("error = %v, want ErrModelFailed, the cause and the source ref", err)
	}
	if len(rig.model.got) != 1 || len(rig.style.texts) != 0 {
		t.Fatalf("model calls %d, style checks %d: want 1 and 0", len(rig.model.got), len(rig.style.texts))
	}
}

func TestOverviewHandlerEmptyAnswerIsAnError(t *testing.T) {
	for _, out := range []string{"", "  \n\t"} {
		rig := overviewNewRig(t, nil, overviewReply{out: out}, overviewReply{out: out}, overviewOK())
		_, err := rig.handle()
		overviewWantModelFailed(t, rig, err, 2)
		if !strings.Contains(err.Error(), "empty") {
			t.Errorf("error %q does not say that the answer is empty", err)
		}
	}
}

func TestOverviewHandlerMalformedAnswerTwiceIsAnError(t *testing.T) {
	cases := []struct{ name, out string }{
		{"not json", "The document is about a tool."},
		{"unknown field", `{"sentences":["a.","b.","c."],"when_to_read":"w","extra":1}`},
		{"trailing data", overviewJSON(overviewClean...) + " thanks"},
		{"two values", overviewJSON(overviewClean...) + overviewJSON(overviewClean...)},
		{"wrong type", `{"sentences":"a.","when_to_read":"w"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rig := overviewNewRig(t, nil, overviewReply{out: c.out}, overviewReply{out: c.out}, overviewOK())
			_, err := rig.handle()
			overviewWantModelFailed(t, rig, err, 2)
		})
	}
}

func TestOverviewHandlerWrongSentencesAreAnError(t *testing.T) {
	cases := []struct{ name, out, want string }{
		{"none", `{"sentences":[],"when_to_read":"w"}`, "0 sentences"},
		{"missing", `{"when_to_read":"w"}`, "0 sentences"},
		{"two", overviewJSON(overviewClean[0], overviewClean[1]), "2 sentences"},
		{"six", overviewJSON("A.", "B.", "C.", "D.", "E.", "F."), "6 sentences"},
		{"empty sentence", overviewJSON(overviewClean[0], "  ", overviewClean[2]), "sentence 2 of the answer is empty"},
		{"empty when line", `{"sentences":["a.","b.","c."],"when_to_read":" "}`, "when_to_read line"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rig := overviewNewRig(t, nil, overviewReply{out: c.out}, overviewReply{out: c.out}, overviewOK())
			_, err := rig.handle()
			overviewWantModelFailed(t, rig, err, 2)
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %q does not say %q", err, c.want)
			}
		})
	}
}

func TestOverviewHandlerRequestCarriesTheParameters(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewOK())
	if _, err := rig.handle(); err != nil {
		t.Fatal(err)
	}
	req := rig.model.got[0]
	system, user := overviewPrompt(rig.src)
	if req.Model() != overviewModelName || req.Temperature() != 1.0 || req.TopP() != 0.95 || req.TopK() != 64 || req.Seed() != 7 || req.MaxTokens() != overviewGenTokens {
		t.Fatalf("request = model %q, temperature %v, top_p %v, top_k %d, seed %d, max tokens %d",
			req.Model(), req.Temperature(), req.TopP(), req.TopK(), req.Seed(), req.MaxTokens())
	}
	if req.System() != system || req.Prompt() != user {
		t.Fatal("the request does not carry the overview prompt")
	}
}

func TestOverviewHandlerResultCarriesTheMeta(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewOK())
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	want := ds.Meta{SourceRef: overviewRef, SourceHash: rig.src.Hash(), Model: overviewModelName, PromptVersion: OverviewPromptVersion}
	if sum.Meta() != want || sum.Meta().PromptVersion != "v1" {
		t.Fatalf("meta = %+v, want %+v", sum.Meta(), want)
	}
}

func TestOverviewHandlerAcceptsAFencedAnswer(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewReply{out: "```json\n" + overviewJSON(overviewClean...) + "\n```"})
	sum, err := rig.handle()
	if err != nil || !slices.Equal(sum.Sentences(), overviewClean) {
		t.Fatalf("sentences = %v, error = %v: want the fenced answer", sum.Sentences(), err)
	}
}

func TestOverviewHandlerAddsAFinalPeriodForTheStyleCheckOnly(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewReply{out: overviewJSON("  One alpha  ", "Two beta!", "Three gamma?")})
	sum, err := rig.handle()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"One alpha", "Two beta!", "Three gamma?"}; !slices.Equal(sum.Sentences(), want) {
		t.Fatalf("sentences = %q, want %q", sum.Sentences(), want)
	}
	if want := "One alpha. Two beta! Three gamma? " + overviewWhen; rig.style.texts[0] != want {
		t.Fatalf("style text = %q, want %q", rig.style.texts[0], want)
	}
}

func TestOverviewHandlerSourceTooLargeIsAnErrorBeforeTheModel(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewOK())
	rig.src = overviewSource(t, strings.Repeat("a", maxPromptSourceRunes+1))
	_, err := rig.handle()
	if !errors.Is(err, ds.ErrInvalid) || !strings.Contains(err.Error(), overviewRef) || !strings.Contains(err.Error(), "second delivery") {
		t.Fatalf("error = %v, want ErrInvalid with the ref and the second delivery", err)
	}
	if len(rig.model.got) != 0 {
		t.Fatalf("model calls %d, want 0", len(rig.model.got))
	}
}

func TestOverviewHandlerLanguage(t *testing.T) {
	for _, lang := range []string{"", "en", "EN"} {
		rig := overviewNewRig(t, nil, overviewOK())
		req := overviewReq()
		req.Lang = lang
		if _, err := rig.h.Handle(context.Background(), rig.src, req); err != nil {
			t.Errorf("language %q: %v", lang, err)
		}
	}
	rig := overviewNewRig(t, nil, overviewOK())
	req := overviewReq()
	req.Lang = "pt"
	_, err := rig.h.Handle(context.Background(), rig.src, req)
	if !errors.Is(err, ds.ErrInvalid) || !strings.Contains(err.Error(), overviewRef) || len(rig.model.got) != 0 {
		t.Fatalf("error = %v, model calls %d: want ErrInvalid with the ref and 0 calls", err, len(rig.model.got))
	}
}

func TestOverviewHandlerIgnoresTheModelRole(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewOK())
	req := overviewReq()
	req.ModelRole = "writer"
	if _, err := rig.h.Handle(context.Background(), rig.src, req); err != nil || rig.model.got[0].Model() != overviewModelName {
		t.Fatalf("error = %v: want the one model of the handler", err)
	}
}

func TestOverviewHandlerCanceledContextStopsBeforeTheModel(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewOK())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := rig.h.Handle(ctx, rig.src, overviewReq())
	if !errors.Is(err, context.Canceled) || len(rig.model.got) != 0 {
		t.Fatalf("error = %v, model calls %d: want context.Canceled and 0 calls", err, len(rig.model.got))
	}
}

func TestOverviewHandlerModelWithNoNameIsAnError(t *testing.T) {
	rig := overviewNewRig(t, nil, overviewOK())
	rig.model.name = ""
	_, err := rig.handle()
	if !errors.Is(err, ds.ErrInvalid) || !strings.Contains(err.Error(), overviewRef) || len(rig.model.got) != 0 {
		t.Fatalf("error = %v, model calls %d: want ErrInvalid with the ref and 0 calls", err, len(rig.model.got))
	}
}
