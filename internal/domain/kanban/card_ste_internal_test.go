package kanban

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/ste"
)

// A reason with no template still gives an order that names the sentence and the reason: a new reason of the lint
// is never dropped.
func TestSteOrder_AReasonWithNoTemplateStillGivesAnOrder(t *testing.T) {
	got := steOrder("new-reason", ste.Sentence{Text: "one two three", Words: 3}, 20, 0)
	want := `Fix the sentence that starts with "one two three": it breaks the rule new-reason.`
	if got != want {
		t.Fatalf("order = %q, want %q", got, want)
	}
}
