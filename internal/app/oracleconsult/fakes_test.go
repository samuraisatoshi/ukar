package oracleconsult

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/app/oraclemiss"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kb"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/tip"
)

// mkResult builds a domrag.Result carrying the tool_name/chunk_type metadata
// the real OracleChunker stamps on every indexed guide chunk (see
// internal/infra/chunker/oracle_chunker.go), so fakes exercise the exact
// extraction path production code relies on.
func mkResult(docID, toolName, chunkType, text string, score float32) domrag.Result {
	return domrag.Result{
		Chunk: domrag.Chunk{
			ID:    docID + "#" + chunkType,
			DocID: docID,
			Text:  text,
			Metadata: map[string]string{
				"tool_name":  toolName,
				"chunk_type": chunkType,
			},
		},
		Score: score,
	}
}

type fakeOracle struct {
	results []domrag.Result
	err     error
	lastK   int
}

func (f *fakeOracle) SearchOracle(_ context.Context, _ string, k int) ([]domrag.Result, error) {
	f.lastK = k
	if f.err != nil {
		return nil, f.err
	}
	return f.results, nil
}

type fakeKB struct {
	entries []kb.KBEntry
	err     error
}

func (f *fakeKB) Search(_ context.Context, _, _ string, _ int, _ []string) ([]kb.KBEntry, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.entries, nil
}

type fakeTip struct {
	tips []tip.Tip
	err  error
}

func (f *fakeTip) Search(_ context.Context, _, _ string, _ int) ([]tip.Tip, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.tips, nil
}

type fakeKanban struct {
	action kanban.Action
	err    error
	lastID string
	calls  int
}

func (f *fakeKanban) NextStep(_ context.Context, cardID string) (kanban.Action, error) {
	f.calls++
	f.lastID = cardID
	if f.err != nil {
		return kanban.Action{}, f.err
	}
	return f.action, nil
}

// fakeMissWriter observes MissRecorder.RecordIfMiss's detached goroutine via
// a buffered channel, so tests can synchronise on it deterministically
// instead of racing or sleeping.
type fakeMissWriter struct {
	saved chan oraclemiss.Miss
}

func newFakeMissWriter() *fakeMissWriter {
	return &fakeMissWriter{saved: make(chan oraclemiss.Miss, 4)}
}

func (f *fakeMissWriter) SaveMiss(_ context.Context, m oraclemiss.Miss) error {
	f.saved <- m
	return nil
}

// fakeToolAdvisor is the CT-CONSULT-2 test double for ToolAdvisor.
type fakeToolAdvisor struct {
	matches []ToolMatch
	err     error
	calls   int
	lastK   int
}

func (f *fakeToolAdvisor) Advise(_ context.Context, _ string, k int) ([]ToolMatch, error) {
	f.calls++
	f.lastK = k
	if f.err != nil {
		return nil, f.err
	}
	return f.matches, nil
}
