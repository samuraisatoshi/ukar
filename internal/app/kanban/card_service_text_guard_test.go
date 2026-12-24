package kbapp

// CD-GROOMING-DET-WRITE-GUARD, task T02: under card policy v2 the writes of card text are refused when the text is over
// a limit, and nothing is stored. Under v1 (no check, or a check that says v1) every text is accepted as before.

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func policyOn(context.Context) bool  { return true }
func policyOff(context.Context) bool { return false }

func rep(s string, n int) string { return strings.Repeat(s, n) }

// guarded gives a card service with the guard on (v2), and its fake repository.
func guarded(on func(context.Context) bool) (*CardService, *fakeCardRepo) {
	svc, cr, _, _ := newCardSvc()
	if on != nil {
		svc.WithCardPolicyV2(on)
	}
	return svc, cr
}

// seedCardWith stores a card in the old format: any text, written before the guard existed.
func seedCardWith(t *testing.T, cr *fakeCardRepo, id, description string, criteria ...string) {
	t.Helper()
	cs := make([]kanban.Criterion, 0, len(criteria))
	for _, d := range criteria {
		cs = append(cs, kanban.Criterion{Description: d})
	}
	c, err := kanban.NewCard(id, "", "title", description, kanban.PriorityHigh, newClock().Now(), cs)
	if err != nil {
		t.Fatal(err)
	}
	if err := cr.SaveCard(context.Background(), c); err != nil {
		t.Fatal(err)
	}
}

func many(n int, text string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = text
	}
	return out
}

func crit(texts ...string) []kanban.Criterion {
	out := make([]kanban.Criterion, 0, len(texts))
	for _, d := range texts {
		out = append(out, kanban.Criterion{Description: d})
	}
	return out
}

// wantRefused checks that err is a refusal with at least one order that starts with prefix.
func wantRefused(t *testing.T, err error, prefix string) {
	t.Helper()
	if !errors.Is(err, kanban.ErrCardShape) {
		t.Fatalf("error = %v, want ErrCardShape", err)
	}
	var cse *kanban.CardShapeError
	if !errors.As(err, &cse) || len(cse.Orders) == 0 {
		t.Fatalf("no orders in %v", err)
	}
	for _, o := range cse.Orders {
		if strings.HasPrefix(o, prefix) {
			return
		}
	}
	t.Fatalf("orders %q have none that starts with %q", cse.Orders, prefix)
}

// --- Create ---------------------------------------------------------------------------------------------------------

func TestTextGuard_CreateRefusesEachLimitAndStoresNothing(t *testing.T) {
	cases := []struct {
		name        string
		description string
		criteria    []kanban.Criterion
		prefix      string
	}{
		{"description over", rep("a", 1001), nil, "Description is 1,001"},
		{"criterion over", "d", crit(rep("b", 401)), "Criterion 1 is 401"},
		{"seven criteria", "d", crit(many(7, "ok")...), "Criteria are 7"},
	}
	for _, tc := range cases {
		for _, id := range []string{"CD-1", ""} { // an explicit id and a generated id
			tc, id := tc, id
			t.Run(tc.name+"/id="+id, func(t *testing.T) {
				svc, cr := guarded(policyOn)
				_, err := svc.Create(context.Background(), "ws-test", id, "T", tc.description, kanban.PriorityHigh, tc.criteria)
				wantRefused(t, err, tc.prefix)
				if len(cr.cards) != 0 {
					t.Fatalf("a refused create stored %d card(s)", len(cr.cards))
				}
				if cr.seqNum != 0 {
					t.Fatalf("a refused create used %d number(s) of the id sequence", cr.seqNum)
				}
			})
		}
	}
}

func TestTextGuard_CreateAcceptsEveryLimitAtTheEdge(t *testing.T) {
	for name, ch := range map[string]string{"ascii": "a", "two bytes": "ü", "four bytes (emoji)": "😀"} {
		ch := ch
		t.Run(name, func(t *testing.T) {
			svc, cr := guarded(policyOn)
			c, err := svc.Create(context.Background(), "ws-test", "CD-1", "T", rep(ch, 1000), kanban.PriorityHigh, crit(append(many(5, "ok"), rep(ch, 400))...))
			if err != nil {
				t.Fatalf("a card at every limit was refused: %v", err)
			}
			if got := cr.cards[c.ID]; len([]rune(got.Description)) != 1000 || len(got.Criteria) != 6 {
				t.Fatalf("stored card = %d runes, %d criteria", len([]rune(got.Description)), len(got.Criteria))
			}
		})
	}
}

func TestTextGuard_CreateUnderV1AcceptsTheOldFormat(t *testing.T) {
	for name, on := range map[string]func(context.Context) bool{"no check at all": nil, "a check that says v1": policyOff} {
		on := on
		t.Run(name, func(t *testing.T) {
			svc, cr := guarded(on)
			if _, err := svc.Create(context.Background(), "ws-test", "CD-1", "T", rep("a", 10000), kanban.PriorityHigh, crit(append(many(8, "ok"), rep("b", 900))...)); err != nil {
				t.Fatalf("a card in the old format was refused under v1: %v", err)
			}
			if got := cr.cards["CD-1"]; len(got.Description) != 10000 || len(got.Criteria) != 9 {
				t.Fatalf("stored card = %d characters, %d criteria", len(got.Description), len(got.Criteria))
			}
		})
	}
}

// --- Update ---------------------------------------------------------------------------------------------------------

func TestTextGuard_UpdateRefusesALongDescriptionAndStoresNothingOfTheCall(t *testing.T) {
	svc, cr := guarded(policyOn)
	seedCardWith(t, cr, "CD-1", "short", "ok", "ok")
	before := cr.cards["CD-1"]

	// A multi-field update: the title and the priority are good, the description is not. Nothing of the call is stored.
	err := svc.Update(context.Background(), "CD-1", "new title", rep("a", 1001), kanban.PriorityLow)
	wantRefused(t, err, "Description is 1,001")
	if !reflect.DeepEqual(cr.cards["CD-1"], before) {
		t.Fatalf("a refused update changed the card:\n before %+v\n after  %+v", before, cr.cards["CD-1"])
	}
	// At the limit it passes, and all fields are stored.
	if err := svc.Update(context.Background(), "CD-1", "new title", rep("a", 1000), kanban.PriorityLow); err != nil {
		t.Fatalf("a description at the limit was refused: %v", err)
	}
	if got := cr.cards["CD-1"]; got.Title != "new title" || got.Priority != kanban.PriorityLow || len(got.Description) != 1000 {
		t.Fatalf("stored card = %+v", got)
	}
}

func TestTextGuard_UpdateOfAnOldCardThatIsAlreadyOverALimit(t *testing.T) {
	svc, cr := guarded(policyOn)
	long := rep("a", 10000)
	seedCardWith(t, cr, "CD-1", long, many(8, "ok")...)
	ctx := context.Background()

	// A call that writes no text passes: a move or a change of title or priority is not blocked.
	if err := svc.Update(ctx, "CD-1", "another title", "", kanban.PriorityLow); err != nil {
		t.Fatalf("a title and priority update of an old card was refused: %v", err)
	}
	if err := svc.Assign(ctx, "CD-1", "agent"); err != nil {
		t.Fatalf("assign: %v", err)
	}
	// The same text sent again is not a change of the text.
	if err := svc.Update(ctx, "CD-1", "", long, ""); err != nil {
		t.Fatalf("the same description sent again was refused: %v", err)
	}
	// Another long text is a write of over-limit text: refused.
	wantRefused(t, svc.Update(ctx, "CD-1", "", rep("x", 10000), ""), "Description is 10,000")
	// A fix passes. The old criteria stay: the guard does not touch them.
	if err := svc.Update(ctx, "CD-1", "", "short again", ""); err != nil {
		t.Fatalf("a fix of the description was refused: %v", err)
	}
	if got := cr.cards["CD-1"]; got.Description != "short again" || len(got.Criteria) != 8 {
		t.Fatalf("stored card = %q, %d criteria", got.Description, len(got.Criteria))
	}
}

func TestTextGuard_UpdateUnderV1WritesAnyText(t *testing.T) {
	svc, cr := guarded(policyOff)
	seedCardWith(t, cr, "CD-1", "short")
	if err := svc.Update(context.Background(), "CD-1", "", rep("a", 10000), ""); err != nil {
		t.Fatalf("v1 refused a long description: %v", err)
	}
	if len(cr.cards["CD-1"].Description) != 10000 {
		t.Fatal("the long description was not stored")
	}
}

// --- AddCriterion ---------------------------------------------------------------------------------------------------

func TestTextGuard_AddCriterionChecksTheLengthAndTheCountAfterTheCall(t *testing.T) {
	ctx := context.Background()
	svc, cr := guarded(policyOn)
	seedCardWith(t, cr, "CD-1", "d", many(5, "ok")...)

	wantRefused(t, svc.AddCriterion(ctx, "CD-1", rep("b", 401)), "Criterion 6 is 401")
	if len(cr.cards["CD-1"].Criteria) != 5 {
		t.Fatalf("a refused criterion was stored: %d criteria", len(cr.cards["CD-1"].Criteria))
	}
	if err := svc.AddCriterion(ctx, "CD-1", rep("😀", 400)); err != nil { // the 6th, at the limit
		t.Fatalf("the 6th criterion at the limit was refused: %v", err)
	}
	// A short 7th criterion breaks the count.
	wantRefused(t, svc.AddCriterion(ctx, "CD-1", "short"), "Criteria are 7")
	if len(cr.cards["CD-1"].Criteria) != 6 {
		t.Fatalf("a 7th criterion was stored: %d criteria", len(cr.cards["CD-1"].Criteria))
	}
}

func TestTextGuard_AddCriterionToAnOldCardThatIsAlreadyOverTheCount(t *testing.T) {
	ctx := context.Background()
	svc, cr := guarded(policyOn)
	seedCardWith(t, cr, "CD-1", "d", many(7, "ok")...)
	wantRefused(t, svc.AddCriterion(ctx, "CD-1", "short"), "Criteria are 8")
	// A description write on the same card passes: the guard does not freeze an old card.
	if err := svc.Update(ctx, "CD-1", "", "new description", ""); err != nil {
		t.Fatalf("a description write on a card with 7 criteria was refused: %v", err)
	}
}

func TestTextGuard_AddCriterionUnderV1AndForAnUnknownCard(t *testing.T) {
	ctx := context.Background()
	svc, cr := guarded(policyOff)
	seedCardWith(t, cr, "CD-1", "d", many(6, "ok")...)
	if err := svc.AddCriterion(ctx, "CD-1", rep("b", 900)); err != nil {
		t.Fatalf("v1 refused a 7th and long criterion: %v", err)
	}
	svc2, _ := guarded(policyOn)
	if err := svc2.AddCriterion(ctx, "CD-NONE", "x"); !errors.Is(err, kanban.ErrNotFound) {
		t.Fatalf("an unknown card under v2 = %v, want ErrNotFound", err)
	}
	svc3, _ := guarded(policyOff)
	if err := svc3.AddCriterion(ctx, "CD-NONE", "x"); !errors.Is(err, kanban.ErrNotFound) {
		t.Fatalf("an unknown card under v1 = %v, want ErrNotFound", err)
	}
}

// --- FieldSet and ArrayOp -------------------------------------------------------------------------------------------

func TestTextGuard_FieldSetOfTheDescription(t *testing.T) {
	ctx := context.Background()
	svc, cr := guarded(policyOn)
	seedCardWith(t, cr, "CD-1", "short", many(8, "ok")...) // 8 criteria: an old card
	before := cr.cards["CD-1"]

	wantRefused(t, svc.FieldSet(ctx, "CD-1", "description", rep("a", 1001)), "Description is 1,001")
	if !reflect.DeepEqual(cr.cards["CD-1"], before) {
		t.Fatal("a refused field-set changed the card")
	}
	for _, ok := range []struct{ key, value string }{{"description", rep("a", 1000)}, {"title", rep("t", 5000)}, {"priority", "low"}} {
		if err := svc.FieldSet(ctx, "CD-1", ok.key, ok.value); err != nil {
			t.Fatalf("field-set %s was refused: %v", ok.key, err)
		}
	}
	// A criterion that is marked met is not a write of text.
	if err := svc.FieldSet(ctx, "CD-1", "ac[0].met", "true"); err != nil {
		t.Fatalf("ac[0].met on an old card was refused: %v", err)
	}
}

func TestTextGuard_ArrayOpAdd(t *testing.T) {
	ctx := context.Background()
	svc, cr := guarded(policyOn)
	seedCardWith(t, cr, "CD-1", "d", many(5, "ok")...)

	wantRefused(t, svc.ArrayOp(ctx, "CD-1", "ac", "add", rep("b", 401), 0), "Criterion 6 is 401")
	if len(cr.cards["CD-1"].Criteria) != 5 {
		t.Fatal("a refused array-op stored a criterion")
	}
	if err := svc.ArrayOp(ctx, "CD-1", "ac", "add", "the sixth", 0); err != nil {
		t.Fatalf("the 6th criterion was refused: %v", err)
	}
	wantRefused(t, svc.ArrayOp(ctx, "CD-1", "ac", "add", "the seventh", 0), "Criteria are 7")
	// A remove is never refused, even on an old card that is over the count.
	seedCardWith(t, cr, "CD-2", "d", many(8, "ok")...)
	if err := svc.ArrayOp(ctx, "CD-2", "ac", "remove", "", 0); err != nil {
		t.Fatalf("a remove on an old card was refused: %v", err)
	}
	if len(cr.cards["CD-2"].Criteria) != 7 {
		t.Fatalf("criteria after the remove = %d, want 7", len(cr.cards["CD-2"].Criteria))
	}
}

func TestTextGuard_ArrayOpEditInPlaceIsSeenAsAChange(t *testing.T) {
	// fakeCardRepo and the database give a card whose criteria slice the mutation may change in place. The guard
	// compares with a copy of the criteria that was taken before the mutation.
	ctx := context.Background()
	svc, cr := guarded(policyOn)
	seedCardWith(t, cr, "CD-1", "d", "ok", "ok")
	wantRefused(t, svc.ArrayOp(ctx, "CD-1", "ac", "add", rep("z", 500), 0), "Criterion 3 is 500")
}

// --- The policy -----------------------------------------------------------------------------------------------------

func TestTextGuard_ThePolicyIsReadOnlyWhenALimitIsBroken(t *testing.T) {
	ctx := context.Background()
	calls := 0
	svc, cr := guarded(func(context.Context) bool { calls++; return true })
	seedCardWith(t, cr, "CD-1", "short", "ok")

	_ = svc.Update(ctx, "CD-1", "title", "fine description", kanban.PriorityLow)
	_ = svc.Assign(ctx, "CD-1", "agent")
	_ = svc.FieldSet(ctx, "CD-1", "title", "x")
	if _, err := svc.Create(ctx, "ws-test", "CD-2", "T", "fine", kanban.PriorityHigh, crit("ok")); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("the policy was read %d times for writes within the limits, want 0", calls)
	}
	_ = svc.Update(ctx, "CD-1", "", rep("a", 1001), "")
	if calls != 1 {
		t.Fatalf("the policy was read %d times for one over-limit write, want 1", calls)
	}
}

func TestTextGuard_ThePolicyChangeAppliesAtOnce(t *testing.T) {
	ctx := context.Background()
	v2 := true
	svc, cr := guarded(func(context.Context) bool { return v2 })
	seedCardWith(t, cr, "CD-1", "short")
	for i, want := range []bool{true, false, true, false} { // refused or not, for the same over-limit write
		v2 = want
		err := svc.Update(ctx, "CD-1", "", rep("a", 1001+i), "")
		if (err != nil) != want {
			t.Fatalf("call %d with v2=%v: error = %v", i, want, err)
		}
	}
}

func TestTextGuard_TheMessageHoldsTheOrders(t *testing.T) {
	svc, _ := guarded(policyOn)
	_, err := svc.Create(context.Background(), "ws-test", "CD-1", "T", rep("a", 1200), kanban.PriorityHigh, crit(rep("b", 450), "ok"))
	if err == nil {
		t.Fatal("want a refusal")
	}
	for _, want := range []string{
		"Description is 1,200 characters, over the limit of 1,000: move the spec to a vault doc and link it.",
		"Criterion 1 is 450 characters, over the limit of 400: shorten it, and move the detail to the vault doc.",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the message does not hold %q: %q", want, err.Error())
		}
	}
}

// countingReader counts the reads of a card.
type countingReader struct {
	*fakeCardRepo
	gets int
}

func (c *countingReader) GetCard(ctx context.Context, id string) (kanban.Card, error) {
	c.gets++
	return c.fakeCardRepo.GetCard(ctx, id)
}

// TestTextGuard_AddCriterionReadsTheCardOnlyUnderV2: under v1 the call is the one of before, with no extra read.
func TestTextGuard_AddCriterionReadsTheCardOnlyUnderV2(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		on        func(context.Context) bool
		wantReads int
	}{{"v2", policyOn, 1}, {"v1", policyOff, 0}, {"no check", nil, 0}} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			cr := newFakeCardRepo()
			seedCardWith(t, cr, "CD-1", "d", "ok")
			reader := &countingReader{fakeCardRepo: cr}
			svc := NewCardService(CardPorts{Reader: reader, Writer: cr, Criteria: cr}, newClock(), "ws-test")
			if tc.on != nil {
				svc.WithCardPolicyV2(tc.on)
			}
			if err := svc.AddCriterion(ctx, "CD-1", "a good criterion"); err != nil {
				t.Fatal(err)
			}
			if reader.gets != tc.wantReads {
				t.Fatalf("%s: the card was read %d times, want %d", tc.name, reader.gets, tc.wantReads)
			}
			if len(cr.cards["CD-1"].Criteria) != 2 {
				t.Fatal("the criterion was not stored")
			}
		})
	}
}
