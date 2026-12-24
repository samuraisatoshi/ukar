package icg

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestHasLinksError_MatchesTheSentinelAndNamesWhatRemains(t *testing.T) {
	err := error(&HasLinksError{EntityID: "prod:bucket:x", EdgeIDs: []string{"e1", "e2"}, ChildIDs: []string{"kid"}})
	if !errors.Is(err, ErrEntityHasLinks) {
		t.Fatal("must match ErrEntityHasLinks with errors.Is")
	}
	if !errors.Is(fmt.Errorf("wrapped: %w", err), ErrEntityHasLinks) {
		t.Error("must keep matching once wrapped")
	}
	var linked *HasLinksError
	if !errors.As(err, &linked) || len(linked.EdgeIDs) != 2 {
		t.Error("errors.As must recover the details")
	}
	for _, want := range []string{"prod:bucket:x", "e1, e2", "2 edge(s)", "1 child", "kid", "cascade=true"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message must say %q, got: %v", want, err)
		}
	}
	if errors.Is(err, ErrEntityNotFound) {
		t.Error("must not match unrelated sentinels")
	}
}

func TestHasLinksError_CapsTheListedIdsButKeepsTheCount(t *testing.T) {
	var edgeIDs []string
	for i := 0; i < maxLinkIDsShown+5; i++ {
		edgeIDs = append(edgeIDs, fmt.Sprintf("edge-%02d", i))
	}
	msg := (&HasLinksError{EntityID: "x", EdgeIDs: edgeIDs}).Error()
	if !strings.Contains(msg, "25 edge(s)") || !strings.Contains(msg, "and 5 more") {
		t.Errorf("want the full count and an 'and 5 more' tail, got: %s", msg)
	}
	if strings.Contains(msg, "edge-24") {
		t.Errorf("ids beyond the cap must not be listed, got: %s", msg)
	}
}

func TestIDTypeSegment_OnlyKnowsTheThreePartShape(t *testing.T) {
	cases := []struct {
		id      string
		wantSeg string
		wantOK  bool
	}{
		{"prod:bucket:logs", "bucket", true},
		{"qa-lb-backend", "", false},
		{"prod:bucket", "", false},
		{"a:b:c:d", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		seg, ok := IDTypeSegment(tc.id)
		if seg != tc.wantSeg || ok != tc.wantOK {
			t.Errorf("IDTypeSegment(%q) = %q,%v; want %q,%v", tc.id, seg, ok, tc.wantSeg, tc.wantOK)
		}
	}
}

func TestWithIDTypeSegment_SwapsOnlyTheTypeSegment(t *testing.T) {
	if got, ok := WithIDTypeSegment("prod:bucket:logs", "dataset"); !ok || got != "prod:dataset:logs" {
		t.Errorf("got %q,%v", got, ok)
	}
	if _, ok := WithIDTypeSegment("qa-lb-backend", "dataset"); ok {
		t.Error("ids of another shape must not be rewritten")
	}
}
