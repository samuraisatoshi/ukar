package memoryindex

import (
	"fmt"
	"testing"
)

// synth makes n memories with a description of about 90 characters and a file name of about 25.
func synth(t *testing.T, n int) []Entry {
	t.Helper()
	out := make([]Entry, 0, n)
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("feedback-memory-%03d-topic", i)
		desc := fmt.Sprintf("Memory number %d keeps a rule about the work of the agents, with a reason and a way to apply it in a session", i)
		out = append(out, mustEntry(t, name+".md", name, desc, KindFeedback))
	}
	return out
}

func tokensAt(es []Entry, o Options, hook int) int {
	o.HookChars = hook
	return Tokens(Render(es, o))
}

func TestTokensDoNotFallWhenTheHookGrows(t *testing.T) {
	// The search by halving needs this: it holds for both shapes and for a text with punctuation.
	for _, shape := range Shapes() {
		o := DefaultOptions()
		o.Shape = shape
		es := append(synth(t, 40), mustEntry(t, "user-p.md", "user-p", "Short, with: punctuation; and — dashes. Then a long tail of words that is cut at some point", KindUser))
		prev := 0
		for h := MinHookChars; h <= MaxHookChars; h++ {
			cur := tokensAt(es, o, h)
			if cur < prev {
				t.Fatalf("shape %s: the index has %d tokens at hook %d and %d at hook %d", shape, prev, h-1, cur, h)
			}
			prev = cur
		}
	}
}

func TestFitPicksTheLongestHookThatFitsTheLimit(t *testing.T) {
	es := synth(t, 60)
	o := DefaultOptions()
	for _, limit := range []int{900, 1200, 1500, 1900} {
		fr := Fit(es, o, limit, MaxHookChars)
		if !fr.Fits || fr.Tokens > limit || fr.Tokens != tokensAt(es, o, fr.HookChars) {
			t.Fatalf("limit %d: result = %+v, want an index that fits and a Tokens that is its size", limit, fr)
		}
		if fr.HookChars < MaxHookChars && tokensAt(es, o, fr.HookChars+1) <= limit {
			t.Fatalf("limit %d: hook %d fits but the fit stopped at %d", limit, fr.HookChars+1, fr.HookChars)
		}
	}
}

func TestFitGivesTheLongestHookWhenEverythingFits(t *testing.T) {
	fr := Fit(synth(t, 5), DefaultOptions(), 100000, 60)
	if !fr.Fits || fr.HookChars != 60 {
		t.Fatalf("result = %+v, want the longest hook of 60", fr)
	}
}

func TestFitWithNoLimitGivesTheLongestHook(t *testing.T) {
	for _, limit := range []int{0, -5} {
		if fr := Fit(synth(t, 30), DefaultOptions(), limit, 70); !fr.Fits || fr.HookChars != 70 || fr.Tokens == 0 {
			t.Fatalf("limit %d: result = %+v", limit, fr)
		}
	}
}

func TestFitGivesTheShortestHookAndSaysSoWhenNothingFits(t *testing.T) {
	fr := Fit(synth(t, 400), DefaultOptions(), FitTarget(2400), MaxHookChars)
	if fr.Fits || fr.HookChars != MinHookChars || fr.Tokens <= FitTarget(2400) {
		t.Fatalf("result = %+v: 400 memories cannot fit 1,920 tokens, even with the shortest hook", fr)
	}
}

func TestFitHandlesAMaxHookBelowTheMinimum(t *testing.T) {
	if fr := Fit(synth(t, 3), DefaultOptions(), 100000, 2); fr.HookChars != MinHookChars || !fr.Fits {
		t.Fatalf("result = %+v, want the minimum hook of %d", fr, MinHookChars)
	}
}

func TestFitKeepsEveryLineUnderTheLineLimit(t *testing.T) {
	es := synth(t, 30)
	// The line limit is 120 characters. A very long name makes a line that the limit cuts, and the fit must still count it.
	long := "feedback-" + fmt.Sprintf("%0100d", 7)
	es = append(es, mustEntry(t, long+".md", long, "A description that would make the line longer than the limit", KindFeedback))
	fr := Fit(es, DefaultOptions(), 5000, MaxHookChars)
	if !fr.Fits {
		t.Fatalf("result = %+v", fr)
	}
	o := DefaultOptions()
	o.HookChars = fr.HookChars
	if over := CheckBudget(Render(es, o), Budget{MaxLineChars: o.MaxLine}); len(over) != 0 {
		t.Fatalf("the fitted index has a line over the limit: %v", over)
	}
}

func TestFitTargetIsAShareOfTheLimit(t *testing.T) {
	if FitShare != 0.8 || FitTarget(2400) != 1920 || FitTarget(0) != 0 || FitTarget(-1) != 0 {
		t.Fatalf("FitShare %v, FitTarget(2400) %d", FitShare, FitTarget(2400))
	}
}

// The three sizes of the card: 90 and 130 memories fit the target with hooks that are shorter as the memories grow, and 400 do not fit.
func TestTheFitStaysInsideTheTargetForNinetyAndOneHundredThirtyMemories(t *testing.T) {
	target := FitTarget(DefaultBudget().MaxTokens)
	prev := MaxHookChars + 1
	for _, n := range []int{30, 90, 130} {
		es := synth(t, n)
		fr := Fit(es, DefaultOptions(), target, MaxHookChars)
		if !fr.Fits || fr.Tokens > target || fr.HookChars > prev {
			t.Fatalf("%d memories: result = %+v, previous hook %d: want a fit inside %d tokens, with a hook that does not grow", n, fr, prev, target)
		}
		prev = fr.HookChars
	}
}

func TestRunwayCountsTheMemoriesThatFitWithHooksOfFortyCharacters(t *testing.T) {
	es := synth(t, 40)
	o := DefaultOptions()
	used := tokensAt(es, o, RunwayHookChars)
	perLine := float64(used-Tokens(Render(nil, withHook(o, RunwayHookChars)))) / 40
	limit := used + 100
	got := Runway(es, o, limit)
	if want := int(100 / perLine); got != want || got < 1 {
		t.Fatalf("Runway = %d, want %d (100 tokens of room at %.2f tokens a line)", got, want, perLine)
	}
	// The runway is real: that many more memories still fit with hooks of 40 characters, and one more may not.
	more := synth(t, 40+got)
	if tokensAt(more, o, RunwayHookChars) > limit+int(perLine+1) {
		t.Fatalf("the index with %d memories has %d tokens, the limit was %d", 40+got, tokensAt(more, o, RunwayHookChars), limit)
	}
}

func withHook(o Options, h int) Options { o.HookChars = h; return o }

func TestRunwayIsZeroWithNoRoomNoEntryOrNoLimit(t *testing.T) {
	es := synth(t, 40)
	o := DefaultOptions()
	full := tokensAt(es, o, RunwayHookChars)
	for name, got := range map[string]int{
		"no room": Runway(es, o, full), "over the limit": Runway(es, o, full-50), "no entry": Runway(nil, o, 1000),
		"no limit": Runway(es, o, 0), "negative limit": Runway(es, o, -1),
	} {
		if got != 0 {
			t.Errorf("%s: Runway = %d, want 0", name, got)
		}
	}
}

func TestTheHookConstantsAreTheOnesOfTheMeasure(t *testing.T) {
	if MaxHookChars != 80 || RunwayHookChars != 40 || MinHookChars != 10 || DefaultOptions().FitMax != MaxHookChars {
		t.Fatalf("max %d, runway %d, min %d, fit max %d", MaxHookChars, RunwayHookChars, MinHookChars, DefaultOptions().FitMax)
	}
}
