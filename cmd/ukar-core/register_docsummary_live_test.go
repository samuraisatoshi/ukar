//go:build live

package main

// Live value check of doc_summarize (card CD-DOC-SUMMARIZE-TOOL-D1, criterion 7).
// It runs the real graph over the real Ollama model and the real files of this repository: no core and no database.
// Usage: scripts/doc-summarize-live.sh. Set DOCSUMMARY_LIVE_OUT to a file path to keep the JSON report.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	dsmodel "github.com/samuraisatoshi/ukar/internal/infra/docsummary/model"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
)

// The targets of the card: the average overview costs at most 15% of the source, and fit is right on 11 of 12 pairs.
const (
	liveMaxAvgRatio = 0.15
	liveMinFitRight = 11
)

// liveOverviewDocs are 8 real documents of this repository, 12 KB to 25 KB each. Most are in Portuguese.
var liveOverviewDocs = []string{
	"docs/oracle-guides/workspace-lifecycle.md",
	"docs/oracle-guides/agent-comm.md",
	"docs/oracle-guides/runbook.md",
	"docs/oracle-guides/swarm.md",
	"docs/Install.md",
	"docs/oracle-guides/errors-reference.md",
	"obsidian-vault/14-Domain-Design/opencode-v2-http-contract.md",
	"obsidian-vault/01-Architecture/07-Distribution-Installation.md",
}

// livePair is a need and a document. A positive pair needs yes or partial and ranges that hold the term in must.
// A negative pair needs no: the document does not discuss the topic (checked with a search before the run).
type livePair struct {
	doc, need string
	positive  bool
	must      string
}

var livePairs = []livePair{
	{"docs/oracle-guides/swarm.md", "Why must I call swarm_run-seal after I start the last worker?", true, "swarm_run-seal"},
	{"docs/oracle-guides/agent-comm.md", "How do I send one message to every agent of a workspace with a single call?", true, "agent_broadcast"},
	{"docs/oracle-guides/runbook.md", "How does runbook prune choose what to remove, and what is the default age?", true, "older_than_days"},
	{"docs/oracle-guides/workspace-lifecycle.md", "How do I archive a workspace without deleting it?", true, "archived"},
	{"obsidian-vault/14-Domain-Design/opencode-v2-http-contract.md", "Which HTTP status does the OpenCode v2 server return when I delete a session?", true, "204"},
	{"docs/Install.md", "How do I check the integrity of the archive that I downloaded?", true, "SHA256SUMS"},
	{"docs/oracle-guides/swarm.md", "How do I configure IAM roles for the Artifact Registry repository?", false, ""},
	{"docs/oracle-guides/agent-comm.md", "How do I archive or delete a workspace?", false, ""},
	{"docs/oracle-guides/runbook.md", "How do I start a swarm worker on a git branch with a runId?", false, ""},
	{"docs/oracle-guides/workspace-lifecycle.md", "How do I send a broadcast message to all agents?", false, ""},
	{"obsidian-vault/14-Domain-Design/opencode-v2-http-contract.md", "Which archive do I download for a Mac with Apple Silicon?", false, ""},
	{"docs/Install.md", "What does the OpenCode v2 endpoint POST /api/session/{id}/prompt return?", false, ""},
}

type liveRoots struct{ root string }

func (r liveRoots) Roots(context.Context) ([]string, error) { return []string{r.root}, nil }

// liveAnswer reads the fields of the three answer types, and the error body.
type liveAnswer struct {
	Text []string `json:"text"`
	When string   `json:"when_to_read"`
	Ste  struct {
		OK         bool `json:"ok"`
		Violations int  `json:"violations"`
	} `json:"ste"`
	Grounded struct {
		OK      bool     `json:"ok"`
		Missing []string `json:"missing"`
	} `json:"grounded"`
	Omitted int    `json:"omitted"`
	Verdict string `json:"verdict"`
	Read    []struct {
		Start int `json:"start"`
		End   int `json:"end"`
	} `json:"read"`
	Err string `json:"error"`
}

type liveOverviewRow struct {
	Doc           string   `json:"doc"`
	Status        int      `json:"status"`
	SourceTokens  int      `json:"source_tokens"`
	AnswerTokens  int      `json:"answer_tokens"`
	ContentTokens int      `json:"content_tokens"`
	Ratio         float64  `json:"ratio"`
	ContentRatio  float64  `json:"content_ratio"`
	SteOK         bool     `json:"ste_ok"`
	Violations    int      `json:"ste_violations"`
	GroundedOK    bool     `json:"grounded_ok"`
	Missing       []string `json:"grounded_missing"`
	Omitted       int      `json:"omitted"`
	Millis        int64    `json:"millis"`
	Sentences     []string `json:"sentences"`
	WhenToRead    string   `json:"when_to_read"`
	Error         string   `json:"error,omitempty"`
}

type liveFitRow struct {
	Doc      string   `json:"doc"`
	Need     string   `json:"need"`
	Positive bool     `json:"positive"`
	Must     string   `json:"must"`
	Status   int      `json:"status"`
	Verdict  string   `json:"verdict"`
	Ranges   [][2]int `json:"ranges"`
	Right    bool     `json:"right"`
	Why      string   `json:"why"`
	Millis   int64    `json:"millis"`
}

type liveReport struct {
	Model           string            `json:"model"`
	Overview        []liveOverviewRow `json:"overview"`
	OverviewOK      int               `json:"overview_ok"`
	AvgRatio        float64           `json:"avg_ratio"`
	AvgContentRatio float64           `json:"avg_content_ratio"`
	Fit             []liveFitRow      `json:"fit"`
	FitRight        int               `json:"fit_right"`
}

func liveTokens(s string) int { return (utf8.RuneCountInString(s) + 3) / 4 }

// liveTimeout is the call timeout of the run. Unset, it is 5 minutes, so that the run measures the real time of each call.
// DOCSUMMARY_LIVE_TIMEOUT=default uses the timeout of production. A duration such as 90s sets another one.
func liveTimeout(t *testing.T) time.Duration {
	t.Helper()
	switch v := os.Getenv("DOCSUMMARY_LIVE_TIMEOUT"); v {
	case "":
		return 5 * time.Minute
	case "default":
		return 0
	default:
		d, err := time.ParseDuration(v)
		if err != nil {
			t.Fatalf("DOCSUMMARY_LIVE_TIMEOUT=%q: %v", v, err)
		}
		return d
	}
}

func liveRepoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("no go.mod in %s: %v", root, err)
	}
	return root
}

// liveCall sends one request through the real HTTP handler. It gives the status, the answer, the tokens of the raw body and the time.
func liveCall(t *testing.T, base, target, typ, need string) (int, liveAnswer, int, int64) {
	t.Helper()
	payload := map[string]string{"target": target, "type": typ}
	if need != "" {
		payload["need"] = need
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, base+"/tools/doc.summarize", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Ukar-Workspace", "LIVE-CHECK")
	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("call %s %s: %v", typ, target, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var ans liveAnswer
	_ = json.Unmarshal(raw, &ans)
	return resp.StatusCode, ans, liveTokens(string(raw)), time.Since(start).Milliseconds()
}

// liveWarmUp loads the model with a tiny request, so that the load time does not count against the 30 second timeout of the tool.
func liveWarmUp(t *testing.T, inf inference.LocalInference) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if _, err := inf.Complete(ctx, inference.CompletionRequest{Prompt: "Reply with the word ok.", MaxTokens: 8, Model: dsmodel.DefaultModel}); err != nil {
		t.Fatalf("warm up %s: %v (is Ollama running and is the model installed?)", dsmodel.DefaultModel, err)
	}
}

// liveUnload asks Ollama to free the memory of the model at the end of the run.
func liveUnload(t *testing.T) {
	t.Helper()
	base := os.Getenv("OLLAMA_URL")
	if base == "" {
		base = "http://localhost:11434"
	}
	body, _ := json.Marshal(map[string]any{"model": dsmodel.DefaultModel, "keep_alive": 0})
	resp, err := http.Post(base+"/api/generate", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Logf("unload %s: %v", dsmodel.DefaultModel, err)
		return
	}
	_ = resp.Body.Close()
}

// liveRangesText gives the text of the lines that the ranges name.
func liveRangesText(lines []string, ranges [][2]int) string {
	var b strings.Builder
	for _, r := range ranges {
		for n := r[0]; n <= r[1] && n <= len(lines); n++ {
			if n >= 1 {
				b.WriteString(lines[n-1])
				b.WriteByte('\n')
			}
		}
	}
	return b.String()
}

func liveOverview(t *testing.T, root, base, doc string) liveOverviewRow {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(root, doc))
	if err != nil {
		t.Fatalf("read %s: %v", doc, err)
	}
	status, ans, answerTokens, ms := liveCall(t, base, doc, "overview", "")
	src := liveTokens(string(text))
	content := liveTokens(strings.Join(ans.Text, " ") + " " + ans.When)
	row := liveOverviewRow{
		Doc: doc, Status: status, SourceTokens: src, AnswerTokens: answerTokens, ContentTokens: content,
		Ratio: float64(answerTokens) / float64(src), ContentRatio: float64(content) / float64(src),
		SteOK: ans.Ste.OK, Violations: ans.Ste.Violations, GroundedOK: ans.Grounded.OK, Missing: ans.Grounded.Missing,
		Omitted: ans.Omitted, Millis: ms, Sentences: ans.Text, WhenToRead: ans.When, Error: ans.Err,
	}
	return row
}

func liveFit(t *testing.T, root, base string, p livePair) liveFitRow {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(root, p.doc))
	if err != nil {
		t.Fatalf("read %s: %v", p.doc, err)
	}
	status, ans, _, ms := liveCall(t, base, p.doc, "fit", p.need)
	row := liveFitRow{Doc: p.doc, Need: p.need, Positive: p.positive, Must: p.must, Status: status, Verdict: ans.Verdict, Millis: ms}
	for _, r := range ans.Read {
		row.Ranges = append(row.Ranges, [2]int{r.Start, r.End})
	}
	switch {
	case status != http.StatusOK:
		row.Why = "status " + http.StatusText(status) + ": " + ans.Err
	case !p.positive:
		row.Right = ans.Verdict == "no"
		row.Why = "negative pair, verdict " + ans.Verdict
	case ans.Verdict != "yes" && ans.Verdict != "partial":
		row.Why = "positive pair, verdict " + ans.Verdict
	case !strings.Contains(strings.ToLower(liveRangesText(strings.Split(string(text), "\n"), row.Ranges)), strings.ToLower(p.must)):
		row.Why = "positive pair, the ranges do not hold " + p.must
	default:
		row.Right = true
		row.Why = "positive pair, the ranges hold " + p.must
	}
	return row
}

func TestDocSummaryLive(t *testing.T) {
	root := liveRepoRoot(t)
	timeout := liveTimeout(t)
	inf := ollama.NewLocalInferenceForModelNoThink(ollama.NewClient(), dsmodel.DefaultModel) // the same constructor as production
	t.Cleanup(func() { liveUnload(t) })
	liveWarmUp(t, inf)
	h, err := buildDocSummary(docSummaryOptions{
		Inference: inf, Roots: liveRoots{root: root}, ModelName: dsmodel.DefaultModel,
		AllowCloud: func() (bool, error) { return false, nil }, CallTimeout: timeout,
	})
	if err != nil {
		t.Fatalf("build the graph: %v", err)
	}
	mux := http.NewServeMux()
	h.Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	rep := liveReport{Model: dsmodel.DefaultModel}
	for _, doc := range liveOverviewDocs {
		row := liveOverview(t, root, srv.URL, doc)
		rep.Overview = append(rep.Overview, row)
		t.Logf("overview %-62s status %d source %5d answer %4d (%.1f%%) content %4d (%.1f%%) ste %v/%d grounded %v/%d omitted %d %d ms",
			doc, row.Status, row.SourceTokens, row.AnswerTokens, 100*row.Ratio, row.ContentTokens, 100*row.ContentRatio,
			row.SteOK, row.Violations, row.GroundedOK, len(row.Missing), row.Omitted, row.Millis)
		if row.Status != http.StatusOK {
			t.Errorf("overview of %s: status %d, error %q", doc, row.Status, row.Error)
			continue
		}
		rep.OverviewOK++
		rep.AvgRatio += row.Ratio
		rep.AvgContentRatio += row.ContentRatio
	}
	if rep.OverviewOK > 0 {
		rep.AvgRatio /= float64(rep.OverviewOK)
		rep.AvgContentRatio /= float64(rep.OverviewOK)
	}
	for _, p := range livePairs {
		row := liveFit(t, root, srv.URL, p)
		rep.Fit = append(rep.Fit, row)
		if row.Right {
			rep.FitRight++
		}
		t.Logf("fit right=%-5v %-9s %-62s | %s (%d ms)", row.Right, row.Verdict, row.Doc, row.Why, row.Millis)
	}
	t.Logf("OVERVIEW answered 200 on %d of %d documents; a failed one is left out of the averages", rep.OverviewOK, len(rep.Overview))
	t.Logf("AVERAGE overview cost of the %d answers: whole answer %.1f%% of the source, content only %.1f%% (target at most %.0f%%)", rep.OverviewOK, 100*rep.AvgRatio, 100*rep.AvgContentRatio, 100*liveMaxAvgRatio)
	t.Logf("FIT right on %d of %d pairs (target at least %d)", rep.FitRight, len(livePairs), liveMinFitRight)
	slowest := int64(0)
	for _, r := range rep.Overview {
		slowest = max(slowest, r.Millis)
	}
	for _, r := range rep.Fit {
		slowest = max(slowest, r.Millis)
	}
	t.Logf("SLOWEST call %d ms; the timeout of the run is %s (0s means the timeout of production)", slowest, timeout)
	if out := os.Getenv("DOCSUMMARY_LIVE_OUT"); out != "" {
		raw, _ := json.MarshalIndent(rep, "", "  ")
		if err := os.WriteFile(out, raw, 0o644); err != nil {
			t.Errorf("write the report %s: %v", out, err)
		}
	}
	if rep.AvgRatio > liveMaxAvgRatio {
		t.Errorf("the average overview costs %.1f%% of the source, the target is at most %.0f%%", 100*rep.AvgRatio, 100*liveMaxAvgRatio)
	}
	if rep.FitRight < liveMinFitRight {
		t.Errorf("fit is right on %d of %d pairs, the target is at least %d", rep.FitRight, len(livePairs), liveMinFitRight)
	}
}
