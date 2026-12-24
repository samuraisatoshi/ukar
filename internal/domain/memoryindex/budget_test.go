package memoryindex

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestDefaultBudgetIsTheOneOfTheOwner(t *testing.T) {
	if b := DefaultBudget(); b.MaxTokens != 2400 || b.MaxLineChars != 120 {
		t.Fatalf("budget = %+v, want 2400 tokens and 120 characters a line", b)
	}
}

func TestTokensAreCharactersOverFourRoundedUp(t *testing.T) {
	for chars, want := range map[int]int{0: 0, 1: 1, 4: 1, 5: 2, 8: 2, 9: 3} {
		if got := Tokens(strings.Repeat("x", chars)); got != want {
			t.Errorf("%d characters: tokens = %d, want %d", chars, got, want)
		}
	}
	if CharsPerToken != 4 || Tokens("≤≤≤≤") != 1 {
		t.Fatal("a multi byte character counts once")
	}
}

func TestCheckBudgetAtTheLimitPassesAndOneOverFails(t *testing.T) {
	b := Budget{MaxTokens: 10}
	if got := CheckBudget(strings.Repeat("x", 40), b); got != nil {
		t.Fatalf("40 characters are 10 tokens: overruns = %v, want none", got)
	}
	got := CheckBudget(strings.Repeat("x", 41), b)
	if len(got) != 1 || got[0] != (Overrun{What: "tokens", Got: 11, Max: 10}) {
		t.Fatalf("41 characters are 11 tokens: overruns = %v", got)
	}
}

func TestCheckBudgetNamesEachLineThatIsTooLong(t *testing.T) {
	index := "short\n" + strings.Repeat("y", 121) + "\n" + strings.Repeat("z", 120) + "\n" + strings.Repeat("w", 130)
	got := CheckBudget(index, Budget{MaxLineChars: 120})
	if len(got) != 2 || got[0] != (Overrun{What: "characters of line 2", Got: 121, Max: 120}) || got[1] != (Overrun{What: "characters of line 4", Got: 130, Max: 120}) {
		t.Fatalf("overruns = %v, want line 2 and line 4 (a line of 120 passes)", got)
	}
}

func TestCheckBudgetZeroMeansNoLimit(t *testing.T) {
	if got := CheckBudget(strings.Repeat("x", 100000), Budget{}); got != nil {
		t.Fatalf("overruns = %v, want none with no limit", got)
	}
}

func TestCosine(t *testing.T) {
	cases := []struct {
		name string
		a, b []float64
		want float64
	}{
		{"same direction", []float64{1, 2}, []float64{2, 4}, 1},
		{"orthogonal", []float64{1, 0}, []float64{0, 1}, 0},
		{"opposite", []float64{1, 0}, []float64{-1, 0}, -1},
		{"different length", []float64{1}, []float64{1, 2}, 0},
		{"zero norm", []float64{0, 0}, []float64{1, 2}, 0},
	}
	for _, c := range cases {
		if got := Cosine(c.a, c.b); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: Cosine = %v, want %v", c.name, got, c.want)
		}
	}
}

func unit(dim, i int) []float64 {
	v := make([]float64, dim)
	v[i] = 1
	return v
}

func TestTop3RateEveryQueryFindsItsOwnLine(t *testing.T) {
	var lines [][]float64
	for i := 0; i < 6; i++ {
		lines = append(lines, unit(6, i))
	}
	if got, err := Top3Rate(lines, lines); err != nil || got != 1 {
		t.Fatalf("rate = %v, error = %v, want 1", got, err)
	}
}

func TestTop3RateTheOwnLineMustBeAmongTheThreeBest(t *testing.T) {
	// The query is near lines 1, 2, 3 and 4 in this order. Its own line is line 0.
	lines := [][]float64{{0, 0, 0, 1}, {1, 0, 0, 0}, {0.9, 0.1, 0, 0}, {0.8, 0.2, 0, 0}, {0.7, 0.3, 0, 0}}
	q := []float64{1, 0, 0, 0}
	queries := [][]float64{q, q, q, q, q}
	// For query 0, three lines (1, 2, 3) and also 4 score higher than line 0: four are better, so a miss.
	// For the queries 1 to 3 the own line is the best or the second or the third: a hit.
	// For query 4, lines 1, 2 and 3 score higher than line 4: three are better, so a miss.
	got, err := Top3Rate(queries, lines)
	if err != nil || math.Abs(got-0.6) > 1e-9 {
		t.Fatalf("rate = %v, error = %v, want 0.6 (queries 1, 2 and 3 hit)", got, err)
	}
}

func TestTop3RateTwoLinesBetterIsStillAHit(t *testing.T) {
	lines := [][]float64{{0.5, 0.5}, {1, 0}, {0.9, 0.1}}
	queries := [][]float64{{1, 0}, {1, 0}, {1, 0}}
	got, err := Top3Rate(queries[:1], lines[:1])
	if err != nil || got != 1 {
		t.Fatalf("one line: rate = %v, error = %v", got, err)
	}
	if got, err := Top3Rate(queries, lines); err != nil || got != 1 {
		t.Fatalf("with 3 lines every query is a hit: rate = %v, error = %v", got, err)
	}
}

func TestTop3RateTieDoesNotPushTheOwnLineDown(t *testing.T) {
	same := []float64{1, 0}
	lines := [][]float64{same, same, same, same, same}
	queries := [][]float64{same, same, same, same, same}
	if got, err := Top3Rate(queries, lines); err != nil || got != 1 {
		t.Fatalf("rate = %v, error = %v, want 1 when all lines tie", got, err)
	}
}

func TestTop3RateRefusesBadInput(t *testing.T) {
	one := [][]float64{{1}}
	for name, args := range map[string][2][][]float64{"different counts": {one, {{1}, {2}}}, "no query": {nil, nil}} {
		if _, err := Top3Rate(args[0], args[1]); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: error = %v, want ErrInvalid", name, err)
		}
	}
}
