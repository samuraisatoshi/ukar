package memoryindex

import "testing"

// The limit is inclusive: an index with exactly limitTokens tokens fits.
func TestFitAcceptsAnIndexWithExactlyTheLimitOfTokens(t *testing.T) {
	es := synth(t, 60)
	o := DefaultOptions()
	for _, h0 := range []int{15, 30, 45, 60} {
		limit := tokensAt(es, o, h0)
		fr := Fit(es, o, limit, MaxHookChars)
		if !fr.Fits || fr.HookChars < h0 || fr.Tokens > limit {
			t.Fatalf("limit %d (the size at hook %d): result = %+v, want a hook of %d or more", limit, h0, fr, h0)
		}
		if fr.HookChars < MaxHookChars && tokensAt(es, o, fr.HookChars+1) <= limit {
			t.Fatalf("limit %d: hook %d fits but the fit stopped at %d", limit, fr.HookChars+1, fr.HookChars)
		}
	}
}

func TestFitOneTokenBelowTheSizeOfAHookGivesAShorterHook(t *testing.T) {
	es := synth(t, 60)
	o := DefaultOptions()
	limit := tokensAt(es, o, 60)
	fr := Fit(es, o, limit-1, MaxHookChars)
	if !fr.Fits || fr.HookChars >= 60 || fr.Tokens > limit-1 {
		t.Fatalf("result = %+v, want a hook shorter than 60 inside %d tokens", fr, limit-1)
	}
}
