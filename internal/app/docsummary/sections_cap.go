package docsummary

import (
	"encoding/json"
	"fmt"
	"sort"
	"unicode/utf8"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// SectionsMaxTokens is the token cap of a sections answer. A token is 4 characters of its JSON.
const SectionsMaxTokens = 400

// capSections builds the answer within the cap. It drops the most nested sections first and counts them in the answer.
func capSections(meta ds.Meta, secs []ds.Section) (ds.Summary, error) {
	order := dropOrder(secs)
	build := func(dropped int) (ds.Summary, bool, error) {
		gone := make([]bool, len(secs))
		for _, i := range order[:dropped] {
			gone[i] = true
		}
		kept := make([]ds.Section, 0, len(secs)-dropped)
		for i, s := range secs {
			if !gone[i] {
				kept = append(kept, s)
			}
		}
		sum, err := ds.NewSections(meta, kept)
		if err == nil && dropped > 0 {
			sum, err = sum.WithOmitted(dropped)
		}
		if err != nil {
			return ds.Summary{}, false, err
		}
		raw, err := json.Marshal(sum)
		if err != nil {
			return ds.Summary{}, false, fmt.Errorf("encode the sections answer of %s: %w", meta.SourceRef, err)
		}
		return sum, tokensOf(raw) <= SectionsMaxTokens, nil
	}
	lo, hi := 0, len(secs)
	for lo < hi {
		mid := (lo + hi) / 2
		_, ok, err := build(mid)
		if err != nil {
			return ds.Summary{}, err
		}
		if ok {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	// The count of omitted sections can add one digit, so the size is not strictly monotone: verify upward.
	for n := lo; n <= len(secs); n++ {
		sum, ok, err := build(n)
		if err != nil {
			return ds.Summary{}, err
		}
		if ok {
			return sum, nil
		}
	}
	return ds.Summary{}, fmt.Errorf("the sections answer of %s is over %d tokens even with no section", meta.SourceRef, SectionsMaxTokens)
}

// tokensOf estimates the tokens of an answer as its characters divided by 4, rounded up.
func tokensOf(raw []byte) int { return (utf8.RuneCount(raw) + 3) / 4 }

// dropOrder lists the indexes of the sections in the order to drop them: the deepest first, then the last first.
func dropOrder(secs []ds.Section) []int {
	depth := depths(secs)
	order := make([]int, len(secs))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		ia, ib := order[a], order[b]
		if depth[ia] != depth[ib] {
			return depth[ia] > depth[ib]
		}
		return ia > ib
	})
	return order
}

// depths gives for each section the number of sections whose range holds it. A top-level section has depth 0.
func depths(secs []ds.Section) []int {
	idx := make([]int, len(secs))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		ra, rb := secs[idx[a]].Range(), secs[idx[b]].Range()
		if ra.Start() != rb.Start() {
			return ra.Start() < rb.Start()
		}
		return ra.End() > rb.End()
	})
	out := make([]int, len(secs))
	var open []int // end lines of the sections that are still open
	for _, i := range idx {
		r := secs[i].Range()
		for len(open) > 0 && open[len(open)-1] < r.Start() {
			open = open[:len(open)-1]
		}
		out[i] = len(open)
		open = append(open, r.End())
	}
	return out
}
