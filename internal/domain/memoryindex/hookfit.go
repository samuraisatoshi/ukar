package memoryindex

// MaxHookChars is the longest hook that a fit tries.
const MaxHookChars = 80

// FitShare is the share of the token limit that a rebuild aims at, so that room for growth remains.
const FitShare = 0.8

// RunwayHookChars is the hook length under which the retrieval falls. The measure on 90 memories gave 93.3% at 40 characters
// and 88.9% at 30, and the gate refuses under 90% (CD-MEMORY-OLLAMA-OPTIMIZER).
const RunwayHookChars = 40

// FitTarget is the number of tokens that a rebuild aims at for a token limit. A limit of 0 or less means no limit, and no target.
func FitTarget(limitTokens int) int {
	if limitTokens <= 0 {
		return 0
	}
	return int(float64(limitTokens) * FitShare)
}

// FitResult is the outcome of a fit. Tokens is the size of the index with HookChars.
// Fits is false when even the shortest hook gives an index over the limit.
type FitResult struct {
	HookChars int
	Tokens    int
	Fits      bool
}

// Fit returns the longest hook length, from MinHookChars to maxHook, whose index has at most limitTokens tokens and no line over
// the line limit of the options. The tokens do not fall when the hook grows, so the search halves the range.
// A limit of 0 or less means no limit, so the result is maxHook. If even the shortest hook does not fit, the result is the
// shortest hook with Fits false: the budget gate then refuses, and the fit never promises that any number of memories fit.
func Fit(entries []Entry, o Options, limitTokens, maxHook int) FitResult {
	probe := func(h int) (tokens int, fits bool) {
		p := o
		p.HookChars = h
		text := Render(entries, p)
		tokens = Tokens(text)
		return tokens, limitTokens <= 0 || (tokens <= limitTokens && len(CheckBudget(text, Budget{MaxLineChars: o.MaxLine})) == 0)
	}
	lo, hi := MinHookChars, max(maxHook, MinHookChars)
	if limitTokens <= 0 {
		tokens, _ := probe(hi)
		return FitResult{HookChars: hi, Tokens: tokens, Fits: true}
	}
	tokens, ok := probe(lo)
	if !ok {
		return FitResult{HookChars: lo, Tokens: tokens}
	}
	best := FitResult{HookChars: lo, Tokens: tokens, Fits: true} // the last hook that fitted
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if t, ok := probe(mid); ok {
			lo, best = mid, FitResult{HookChars: mid, Tokens: t, Fits: true}
		} else {
			hi = mid - 1
		}
	}
	return best
}

// Runway is the number of memories that can still be added while the hooks stay at RunwayHookChars or more:
// the room under limitTokens, divided by the tokens of an average line at that length. It is 0 when there is no room, no entry or no limit.
func Runway(entries []Entry, o Options, limitTokens int) int {
	if len(entries) == 0 || limitTokens <= 0 {
		return 0
	}
	p := o
	p.HookChars = RunwayHookChars
	used := Tokens(Render(entries, p))
	room := limitTokens - used
	perLine := float64(used-Tokens(Render(nil, p))) / float64(len(entries))
	if room <= 0 || perLine <= 0 {
		return 0
	}
	return int(float64(room) / perLine)
}
