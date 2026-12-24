package memoryindex

import (
	"context"
	"fmt"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

// An index that was written by hand or by Claude Code in the link shape, with some lines in the plain shape.
const mixedIndex = "# Memory index\n\n- feedback-alpha.md — trains\n- [bravo](feedback-bravo.md) — boats\n- gone.md — gone\n- [self](MEMORY.md)\n"

func TestAuditReadsAnIndexThatMixesBothShapes(t *testing.T) {
	s, sink, _ := setup(t, fiveEntries(t), mixedIndex, &fakeEmbedder{vec: keywordVec}, ds.DefaultBudget())
	rep, err := s.Audit(context.Background(), "WS", true)
	if err != nil || rep.Retrieval == nil {
		t.Fatalf("report = %+v, error = %v", rep, err)
	}
	if fmt.Sprint(rep.Coverage.Missing) != "[feedback-charlie.md feedback-delta.md feedback-echo.md]" || fmt.Sprint(rep.Coverage.Broken) != "[gone.md]" {
		t.Fatalf("coverage = %+v: want 3 missing, gone.md broken, and no complaint about MEMORY.md", rep.Coverage)
	}
	r := *rep.Retrieval
	if r.Current != 0.4 || r.CurrentMissing != 3 || r.Proposed != 1 {
		t.Fatalf("retrieval = %+v: the plain line of alpha and the link line of bravo both count as lines of their files", r)
	}
	if sink.calls() != 0 {
		t.Fatal("an audit wrote the index")
	}
}

func TestRebuildReplacesTheLinkLinesWithPlainLines(t *testing.T) {
	s, sink, _ := setup(t, fiveEntries(t), oldIndex, &fakeEmbedder{vec: keywordVec}, ds.DefaultBudget())
	res, err := s.Rebuild(context.Background(), "WS", RebuildRequest{Confirm: true})
	if err != nil || !res.Applied || len(sink.texts) != 1 {
		t.Fatalf("result = %+v, error = %v, writes %d", res, err, len(sink.texts))
	}
	written := sink.texts[0]
	if strings.Contains(written, "](") || !strings.Contains(written, "\n- feedback-alpha.md — ") || strings.Contains(written, "ghost") {
		t.Fatalf("the new index must be plain and hold only the topic files:\n%s", written)
	}
}

func TestARebuildInTheLinkShapeWritesLinkLines(t *testing.T) {
	opts := ds.DefaultOptions()
	opts.Shape = ds.ShapeLink
	p := &provider{f: ds.Folder{Source: fakeSource{entries: fiveEntries(t)}, Index: memIndex{snap: ds.SnapshotOf(oldIndex)}, Sink: &recSink{}}}
	s, err := NewService(p, &fakeEmbedder{vec: keywordVec}, opts, ds.DefaultBudget())
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Rebuild(context.Background(), "WS", RebuildRequest{Confirm: true})
	sink := p.f.Sink.(*recSink)
	if err != nil || !res.Applied || len(sink.texts) != 1 || !strings.Contains(sink.texts[0], "\n- [alpha](feedback-alpha.md) — ") {
		t.Fatalf("result = %+v, error = %v, texts = %v", res, err, sink.texts)
	}
}

func TestARebuiltIndexIsReadBackAsComplete(t *testing.T) {
	// The index that a rebuild writes has a line for each memory, in the shape that it wrote, so the next audit finds nothing missing.
	for _, shape := range ds.Shapes() {
		opts := ds.DefaultOptions()
		opts.Shape = shape
		text := ds.Render(fiveEntries(t), opts)
		s, _, _ := setup(t, fiveEntries(t), text, &fakeEmbedder{vec: keywordVec}, ds.DefaultBudget())
		rep, err := s.Audit(context.Background(), "WS", false)
		if err != nil || len(rep.Coverage.Missing) != 0 || len(rep.Coverage.Broken) != 0 {
			t.Errorf("shape %s: coverage = %+v, error = %v", shape, rep.Coverage, err)
		}
	}
}
