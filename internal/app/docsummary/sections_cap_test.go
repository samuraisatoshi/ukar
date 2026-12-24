package docsummary

import (
	"reflect"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

func TestDepthsCountTheSectionsThatHoldASection(t *testing.T) {
	secs := []ds.Section{
		mustSection(t, "A", 1, 20),
		mustSection(t, "A.1", 2, 9),
		mustSection(t, "A.1.a", 3, 4),
		mustSection(t, "A.2", 10, 20),
		mustSection(t, "B", 21, 30),
	}
	if got, want := depths(secs), []int{0, 1, 2, 1, 0}; !reflect.DeepEqual(got, want) {
		t.Fatalf("depths = %v, want %v", got, want)
	}
}

func TestDepthsDoNotDependOnTheOrderOfTheInput(t *testing.T) {
	secs := []ds.Section{mustSection(t, "child", 2, 3), mustSection(t, "parent", 1, 9)}
	if got, want := depths(secs), []int{1, 0}; !reflect.DeepEqual(got, want) {
		t.Fatalf("depths = %v, want %v", got, want)
	}
}

func TestDropOrderIsDeepestFirstThenLastFirst(t *testing.T) {
	secs := []ds.Section{
		mustSection(t, "A", 1, 9),
		mustSection(t, "A.1", 2, 3),
		mustSection(t, "A.2", 4, 5),
		mustSection(t, "B", 10, 19),
		mustSection(t, "B.1", 11, 12),
	}
	if got, want := dropOrder(secs), []int{4, 2, 1, 3, 0}; !reflect.DeepEqual(got, want) {
		t.Fatalf("drop order = %v, want %v", got, want)
	}
}

func TestTokensOfRoundsUp(t *testing.T) {
	for n, want := range map[int]int{0: 0, 1: 1, 4: 1, 5: 2, 400: 100, 401: 101} {
		if got := tokensOf(make([]byte, n)); got != want {
			t.Errorf("tokensOf(%d bytes) = %d, want %d", n, got, want)
		}
	}
}
