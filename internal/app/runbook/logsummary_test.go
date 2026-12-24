package runbookapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeCompleter struct {
	calls int
	fn    func(prompt string) string
}

func (f *fakeCompleter) Complete(_ context.Context, prompt string) (string, error) {
	f.calls++
	if f.fn != nil {
		return f.fn(prompt), nil
	}
	return "resumo", nil
}

func TestPreFilterLog_CollapsesAndKeepsSignal(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 50; i++ {
		b.WriteString("downloading...\n") // repeated noise
	}
	b.WriteString("ERROR: connection refused\n")
	b.WriteString("done\n")
	out := preFilterLog(b.String(), DefaultSummarizeOpts())
	if !strings.Contains(out, "(× 50)") {
		t.Errorf("repeated lines should be collapsed with a count, got:\n%s", out)
	}
	if !strings.Contains(out, "connection refused") {
		t.Errorf("signal (error) line must be preserved, got:\n%s", out)
	}
}

func TestChunkText(t *testing.T) {
	s := strings.Repeat("linha de log\n", 1000) // ~13KB
	chunks := chunkText(s, 2000)
	if len(chunks) < 5 {
		t.Errorf("expected several chunks, got %d", len(chunks))
	}
	for _, c := range chunks {
		if len(c) > 2000+len("linha de log\n") {
			t.Errorf("chunk exceeds budget: %d", len(c))
		}
	}
}

func writeLog(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "step-0.log")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSummarizeLog_SmallSingleCall(t *testing.T) {
	path := writeLog(t, "build ok\nall tests passed\n")
	fc := &fakeCompleter{}
	sum, err := SummarizeLog(context.Background(), fc, path, "step 0", DefaultSummarizeOpts())
	if err != nil {
		t.Fatalf("summarize: %v", err)
	}
	if fc.calls != 1 {
		t.Errorf("small log should need 1 LLM call, got %d", fc.calls)
	}
	if !strings.HasSuffix(strings.TrimSpace(sum), path) {
		t.Errorf("summary must end with the absolute log path, got:\n%s", sum)
	}
}

func TestSummarizeLog_LargeMapReduce(t *testing.T) {
	// Build a log large enough to force multiple chunks.
	var b strings.Builder
	for i := 0; i < 4000; i++ {
		b.WriteString(fmt.Sprintf("step %d: doing work item %d with details\n", i, i))
	}
	path := writeLog(t, b.String())
	opts := SummarizeOpts{MaxBytes: 5 << 20, ChunkChars: 4000, MaxChunks: 20, HeadLines: 40, TailLines: 80}
	fc := &fakeCompleter{fn: func(string) string { return "parcial" }}
	sum, err := SummarizeLog(context.Background(), fc, path, "step 0", opts)
	if err != nil {
		t.Fatalf("summarize: %v", err)
	}
	if fc.calls < 2 {
		t.Errorf("large log should trigger map-reduce (multiple calls), got %d", fc.calls)
	}
	if !strings.Contains(sum, path) {
		t.Errorf("summary must reference the log path")
	}
}

func TestSummarizeLog_EmptyLog_ShortCircuits(t *testing.T) {
	path := writeLog(t, "   \n\t\n")
	fc := &fakeCompleter{}
	sum, err := SummarizeLog(context.Background(), fc, path, "step 0", DefaultSummarizeOpts())
	if err != nil {
		t.Fatalf("summarize: %v", err)
	}
	if fc.calls != 0 {
		t.Errorf("empty log must NOT call the LLM, got %d calls", fc.calls)
	}
	if !strings.Contains(sum, "sem saída") {
		t.Errorf("empty log should yield canned summary, got: %q", sum)
	}
	if !strings.Contains(sum, path) {
		t.Errorf("summary must still reference the log path")
	}
}

func TestSummarizeLog_TruncationNote(t *testing.T) {
	path := writeLog(t, strings.Repeat("x", 5000))
	opts := DefaultSummarizeOpts()
	opts.MaxBytes = 1000 // force truncation
	fc := &fakeCompleter{}
	sum, err := SummarizeLog(context.Background(), fc, path, "step 0", opts)
	if err != nil {
		t.Fatalf("summarize: %v", err)
	}
	if !strings.Contains(sum, "truncado") {
		t.Errorf("expected truncation note, got:\n%s", sum)
	}
}
