package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func topic(name, kind, desc, body string) string {
	return fmt.Sprintf("---\nname: %s\ndescription: %s\nmetadata:\n  type: %s\n---\n\n%s\n", name, desc, kind, body)
}

// memoryFixture writes 6 topic files and an old index. Each topic has words of its own.
func memoryFixture(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "memory")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	topics := map[string]string{
		"feedback-trains.md": topic("feedback-trains", "feedback", "Trains run on rails and carry freight", "Trains run on rails."),
		"feedback-boats.md":  topic("feedback-boats", "feedback", "Boats float on water and carry people", "Boats float on water."),
		"feedback-planes.md": topic("feedback-planes", "feedback", "Planes fly in the air and carry cargo", "Planes fly in the air."),
		"reference-roads.md": topic("reference-roads", "reference", "Roads connect cities and towns", "Roads connect cities."),
		"project-bridges.md": topic("project-bridges", "project", "Bridges cross rivers and valleys", "Bridges cross rivers."),
		"user-profile.md":    topic("user-profile", "user", "The user likes dense answers", "The user likes dense answers."),
	}
	for n, text := range topics {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "MEMORY.md"), []byte("old index\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// ollamaWith serves /api/embed with the vector function.
func ollamaWith(t *testing.T, vec func(text string) []float64) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		vecs := make([][]float64, len(in.Input))
		for i, s := range in.Input {
			vecs[i] = vec(s)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": vecs})
	}))
}

// fakeOllama gives a vector that counts the letters of a text, so that similar texts are close.
func fakeOllama(t *testing.T) *httptest.Server {
	t.Helper()
	return ollamaWith(t, func(s string) []float64 {
		v := make([]float64, 26)
		for _, c := range strings.ToLower(s) {
			if c >= 'a' && c <= 'z' {
				v[c-'a']++
			}
		}
		return v
	})
}

// weakOllama makes the lines of three memories win for every opening. The other three memories are not found: a rate of 3 of 6.
func weakOllama(t *testing.T) *httptest.Server {
	t.Helper()
	return ollamaWith(t, func(s string) []float64 {
		isLine := strings.HasPrefix(s, "- ")
		for _, f := range []string{"feedback-trains.md", "feedback-boats.md", "feedback-planes.md"} {
			if isLine && strings.Contains(s, f) {
				return []float64{1, 0}
			}
		}
		if isLine {
			return []float64{0, 1}
		}
		return []float64{1, 0}
	})
}

func exec(args ...string) (code int, out, errOut string) {
	var o, e bytes.Buffer
	code = run(args, &o, &e)
	return code, o.String(), e.String()
}

func folderHash(t *testing.T, dir string) [32]byte {
	t.Helper()
	h := sha256.New()
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		raw, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		h.Write([]byte(e.Name()))
		h.Write(raw)
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

func TestPlanOnlyReportsAndChangesNothing(t *testing.T) {
	dir := memoryFixture(t)
	srv := fakeOllama(t)
	defer srv.Close()
	before := folderHash(t, dir)
	code, out, errOut := exec("-memory-dir", dir, "-ollama-url", srv.URL)
	if code != 0 || errOut != "" || !strings.Contains(out, "ENTRIES 6") || !strings.Contains(out, "RETRIEVAL top-3 current 0% proposed") || !strings.Contains(out, "RESULT: ok, nothing written") {
		t.Fatalf("exit %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
	for _, want := range []string{"INDEX NOW 10 chars", "COVERAGE missing 6, broken 0", "MISSING LINKS: feedback-boats.md", "no line now 6"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout does not hold %q:\n%s", want, out)
		}
	}
	if folderHash(t, dir) != before {
		t.Fatal("a plan must change nothing in the memory folder")
	}
}

func TestPrintShowsTheProposedIndex(t *testing.T) {
	dir := memoryFixture(t)
	srv := fakeOllama(t)
	defer srv.Close()
	_, out, _ := exec("-memory-dir", dir, "-ollama-url", srv.URL, "-print")
	for _, want := range []string{"--- proposed index ---", "# Memory index", "## About the user", "## Feedback", "## Reference", "## Project", "- feedback-trains.md — Trains run on rails and carry freight"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout does not hold %q:\n%s", want, out)
		}
	}
}

func TestPlanWithoutTheRetrievalCheckNeedsNoOllama(t *testing.T) {
	code, out, _ := exec("-memory-dir", memoryFixture(t), "-verify=false", "-print")
	if code != 0 || strings.Contains(out, "RETRIEVAL") || !strings.Contains(out, "COVERAGE missing 6") || !strings.Contains(out, "--- proposed index ---") {
		t.Fatalf("exit %d, stdout:\n%s", code, out)
	}
}

func TestApplyReplacesTheIndexWithAVerifiedBackup(t *testing.T) {
	dir := memoryFixture(t)
	archive := filepath.Join(t.TempDir(), "archive")
	srv := fakeOllama(t)
	defer srv.Close()
	code, out, errOut := exec("-memory-dir", dir, "-ollama-url", srv.URL, "-archive-dir", archive, "-apply")
	if code != 0 || errOut != "" || !strings.Contains(out, "RESULT: index replaced") || !strings.Contains(out, "BACKUP SHA256 ") {
		t.Fatalf("exit %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
	newIndex, _ := os.ReadFile(filepath.Join(dir, "MEMORY.md"))
	matches, _ := filepath.Glob(filepath.Join(archive, "*", "MEMORY-*.md"))
	if !strings.HasPrefix(string(newIndex), "# Memory index") || len(matches) != 1 {
		t.Fatalf("index %q, backups %v", newIndex, matches)
	}
	if old, _ := os.ReadFile(matches[0]); string(old) != "old index\n" {
		t.Fatalf("backup = %q, want the old index", old)
	}
}

func TestApplyTwiceMakesNoSecondBackupAndSaysUnchanged(t *testing.T) {
	dir := memoryFixture(t)
	archive := filepath.Join(t.TempDir(), "archive")
	srv := fakeOllama(t)
	defer srv.Close()
	args := []string{"-memory-dir", dir, "-ollama-url", srv.URL, "-archive-dir", archive, "-apply"}
	if code, _, _ := exec(args...); code != 0 {
		t.Fatalf("first apply: exit %d", code)
	}
	afterFirst, _ := os.ReadFile(filepath.Join(dir, "MEMORY.md"))
	code, out, errOut := exec(args...)
	if code != 0 || !strings.Contains(out, "RESULT: unchanged") || errOut != "" {
		t.Fatalf("second apply: exit %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
	if now, _ := os.ReadFile(filepath.Join(dir, "MEMORY.md")); string(now) != string(afterFirst) {
		t.Fatal("the second apply changed the index")
	}
	if matches, _ := filepath.Glob(filepath.Join(archive, "*", "MEMORY-*.md")); len(matches) != 1 {
		t.Fatalf("backups = %v, want only the first one", matches)
	}
}

func TestApplyRefusesWhenTheIndexChangesAfterThePlan(t *testing.T) {
	// Four runs start at the same time, each with its own service and so with no shared lock. The sink must keep the file whole.
	dir := memoryFixture(t)
	archive := filepath.Join(t.TempDir(), "archive")
	srv := fakeOllama(t)
	defer srv.Close()
	codes := make([]int, 4)
	errs := make([]string, 4)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _, errs[i] = exec("-memory-dir", dir, "-ollama-url", srv.URL, "-archive-dir", archive, "-apply")
		}()
	}
	wg.Wait()
	won := 0
	for i, c := range codes {
		switch {
		case c == 0:
			won++
		case c == 2 && (strings.Contains(errs[i], "version") || strings.Contains(errs[i], "already exists")):
		default:
			t.Errorf("run %d: exit %d, stderr %q: want 0, or 2 with a conflict", i, c, errs[i])
		}
	}
	if won < 1 {
		t.Fatalf("exit codes %v: at least one run must replace the index", codes)
	}
	newIndex, _ := os.ReadFile(filepath.Join(dir, "MEMORY.md"))
	if !strings.HasPrefix(string(newIndex), "# Memory index") || !strings.HasSuffix(string(newIndex), "\n") {
		t.Fatalf("the index is not whole: %q", newIndex)
	}
	backups, _ := filepath.Glob(filepath.Join(archive, "*", "MEMORY-*.md"))
	for _, b := range backups {
		if old, _ := os.ReadFile(b); string(old) != "old index\n" {
			t.Errorf("backup %s = %q, want the old index", b, old)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

func TestRetrievalBelowTheMinimumRefusesAndWritesNothing(t *testing.T) {
	dir := memoryFixture(t)
	srv := weakOllama(t)
	defer srv.Close()
	before := folderHash(t, dir)
	code, out, _ := exec("-memory-dir", dir, "-ollama-url", srv.URL, "-archive-dir", t.TempDir(), "-apply")
	if code != 1 || !strings.Contains(out, "RESULT: refused") || !strings.Contains(out, "proposed 50%") || !strings.Contains(out, "GATE: the retrieval of the proposed index is 50%, the minimum is 90%") || folderHash(t, dir) != before {
		t.Fatalf("exit %d, stdout:\n%s", code, out)
	}
	// The same plan passes when the caller accepts 50%, and the dry run shows the gate without an apply.
	if code, out, _ := exec("-memory-dir", dir, "-ollama-url", srv.URL, "-min-top3", "0.4"); code != 0 || strings.Contains(out, "GATE:") {
		t.Fatalf("min 0.4: exit %d, stdout:\n%s", code, out)
	}
}

func TestLineOverTheBudgetRefusesAndWritesNothing(t *testing.T) {
	dir := memoryFixture(t)
	long := "feedback-" + strings.Repeat("very-long-name-", 10)
	if err := os.WriteFile(filepath.Join(dir, long+".md"), []byte(topic(long, "feedback", "Some description", "Body.")), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := fakeOllama(t)
	defer srv.Close()
	before := folderHash(t, dir)
	code, out, _ := exec("-memory-dir", dir, "-ollama-url", srv.URL, "-archive-dir", t.TempDir(), "-apply")
	if code != 1 || !strings.Contains(out, "OVER BUDGET: characters of line") || folderHash(t, dir) != before {
		t.Fatalf("exit %d, stdout:\n%s", code, out)
	}
	if code, out, _ := exec("-memory-dir", dir, "-verify=false"); code != 1 || !strings.Contains(out, "RESULT: refused (a limit failed)") {
		t.Fatalf("verify=false: exit %d, stdout:\n%s", code, out)
	}
}

func TestBadUseExitsTwo(t *testing.T) {
	dir := memoryFixture(t)
	cases := map[string][]string{
		"no memory dir":         {},
		"apply with no archive": {"-memory-dir", dir, "-apply"},
		"apply without verify":  {"-memory-dir", dir, "-apply", "-archive-dir", t.TempDir(), "-verify=false"},
		"bad flag":              {"-nope"},
		"missing folder":        {"-memory-dir", filepath.Join(t.TempDir(), "nope"), "-verify=false"},
		"min above 1":           {"-memory-dir", dir, "-min-top3", "1.01"},
		"drop above 1":          {"-memory-dir", dir, "-max-drop", "2"},
	}
	for name, args := range cases {
		if code, _, errOut := exec(args...); code != 2 || errOut == "" {
			t.Errorf("%s: exit %d, stderr %q: want 2 and a message", name, code, errOut)
		}
	}
}

func TestOllamaDownExitsTwoAndWritesNothing(t *testing.T) {
	dir := memoryFixture(t)
	srv := fakeOllama(t)
	url := srv.URL
	srv.Close()
	before := folderHash(t, dir)
	code, _, errOut := exec("-memory-dir", dir, "-ollama-url", url, "-archive-dir", t.TempDir(), "-apply")
	if code != 2 || !strings.Contains(errOut, "call "+url) || folderHash(t, dir) != before {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}

func TestANonLocalOllamaIsRefusedBeforeAnyTextIsSent(t *testing.T) {
	dir := memoryFixture(t)
	before := folderHash(t, dir)
	code, _, errOut := exec("-memory-dir", dir, "-ollama-url", "https://example.com", "-archive-dir", t.TempDir(), "-apply")
	if code != 2 || !strings.Contains(errOut, "not local") && !strings.Contains(errOut, "no text is sent") || folderHash(t, dir) != before {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}

func TestBadTopicFileExitsTwoAndNamesIt(t *testing.T) {
	dir := memoryFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "broken.md"), []byte("no frontmatter"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := exec("-memory-dir", dir, "-verify=false"); code != 2 || !strings.Contains(errOut, "broken.md") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}
