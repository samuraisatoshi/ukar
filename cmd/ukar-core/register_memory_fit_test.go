package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMemoryWiringShowsTheHookLengthTheShapeAndTheRunwayAndWritesPlainLines(t *testing.T) {
	w := newMemoryWorld(t)
	srv := ollamaFor(t, letters, new(atomic.Int32))
	defer srv.Close()
	mux := w.mux(t, srv.URL)

	code, m, body := call(mux, auditRoute, `{}`, true)
	prop, _ := m["proposed"].(map[string]any)
	hook, _ := prop["hook_chars"].(float64)
	runway, hasRunway := prop["runway"].(float64)
	if code != 200 || hook < 10 || hook > 80 || prop["shape"] != "plain" || !hasRunway || runway < 0 {
		t.Fatalf("audit: status %d, proposed %v, body %s", code, prop, body)
	}

	code, m, body = call(mux, rebuildRoute, `{"confirm":true,"min_top3":0.1}`, true)
	if code != 200 || m["mode"] != "applied" {
		t.Fatalf("confirm: status %d, body %s", code, body)
	}
	written := w.index(t)
	if strings.Contains(written, "](") || !strings.Contains(written, "\n- feedback-trains.md — ") {
		t.Fatalf("the index that the route wrote must have plain lines:\n%s", written)
	}
	// The next audit reads the index that was written, in the plain shape: nothing is missing and nothing is broken.
	code, m, body = call(mux, auditRoute, `{"verify":true}`, true)
	cov, _ := m["coverage"].(map[string]any)
	if code != 200 || cov["missing_total"] != 0.0 || cov["broken_total"] != 0.0 {
		t.Fatalf("audit of the new index: status %d, body %s", code, body)
	}
	if ret, _ := m["retrieval"].(map[string]any); ret["current_missing"] != 0.0 {
		t.Fatalf("the retrieval of the plain index must find a line for each memory: %s", body)
	}
	backups, _ := filepath.Glob(filepath.Join(w.archive, "*", "MEMORY-*.md"))
	if old, _ := os.ReadFile(backups[0]); len(backups) != 1 || string(old) != "old index\n" {
		t.Fatalf("backups = %v", backups)
	}
}
