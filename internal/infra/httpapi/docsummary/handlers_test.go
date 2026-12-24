package docsummaryhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	app "github.com/samuraisatoshi/ukar/internal/app/docsummary"
	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

const testWorkspace = "WS-TEST"

// fakeSummarizer records the call and gives a canned answer.
type fakeSummarizer struct {
	sum   ds.Summary
	err   error
	calls int
	req   app.Request
	ctx   context.Context
}

var _ app.Summarizer = (*fakeSummarizer)(nil)

func (f *fakeSummarizer) Summarize(ctx context.Context, req app.Request) (ds.Summary, error) {
	f.calls++
	f.req, f.ctx = req, ctx
	return f.sum, f.err
}

func testMeta(model, prompt string) ds.Meta {
	return ds.Meta{SourceRef: "ref:file:docs/a.md", SourceHash: ds.HashOf("a"), Model: model, PromptVersion: prompt}
}

func testRange(t *testing.T, start, end int) ds.Range {
	t.Helper()
	rng, err := ds.NewRange(start, end)
	if err != nil {
		t.Fatalf("NewRange(%d, %d): %v", start, end, err)
	}
	return rng
}

func sectionsSummary(t *testing.T) ds.Summary {
	t.Helper()
	sec, err := ds.NewSection("Intro", testRange(t, 1, 5))
	if err != nil {
		t.Fatalf("NewSection: %v", err)
	}
	sum, err := ds.NewSections(testMeta("", ""), []ds.Section{sec})
	if err != nil {
		t.Fatalf("NewSections: %v", err)
	}
	return sum
}

func overviewSummary(t *testing.T) ds.Summary {
	t.Helper()
	sum, err := ds.NewOverview(testMeta("m1", "v1"), []string{"One.", "Two.", "Three."}, "Read it before a release.", ds.Style{OK: true}, ds.Grounding{OK: true})
	if err != nil {
		t.Fatalf("NewOverview: %v", err)
	}
	return sum
}

func fitSummary(t *testing.T) ds.Summary {
	t.Helper()
	need, err := ds.NewNeed("how to deploy")
	if err != nil {
		t.Fatalf("NewNeed: %v", err)
	}
	sum, err := ds.NewFit(testMeta("m1", "v1"), need, ds.VerdictYes, []ds.Range{testRange(t, 2, 4)}, ds.Style{OK: true}, ds.Grounding{OK: true})
	if err != nil {
		t.Fatalf("NewFit: %v", err)
	}
	return sum
}

func newMux(t *testing.T, svc app.Summarizer) *http.ServeMux {
	t.Helper()
	h, err := NewHandlers(svc)
	if err != nil {
		t.Fatalf("NewHandlers: %v", err)
	}
	mux := http.NewServeMux()
	h.Register(mux)
	return mux
}

// do sends a POST to the endpoint. An empty ws sends no workspace header.
func do(mux *http.ServeMux, body, ws string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/tools/doc.summarize", strings.NewReader(body))
	if ws != "" {
		req.Header.Set(workspaceHeader, ws)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func post(mux *http.ServeMux, body string) *httptest.ResponseRecorder {
	return do(mux, body, testWorkspace)
}

const validBody = `{"target":"docs/a.md","type":"sections"}`

// errorBody checks that the answer is JSON with an error key, and gives the text of that key.
func errorBody(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var out map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("the error body %q is not JSON: %v", rec.Body.String(), err)
	}
	msg, ok := out["error"]
	if !ok || msg == "" {
		t.Fatalf("the error body %q has no error text", rec.Body.String())
	}
	return msg
}

func TestNewHandlersRejectsNilSummarizer(t *testing.T) {
	h, err := NewHandlers(nil)
	if !errors.Is(err, ds.ErrInvalid) || h != nil {
		t.Fatalf("NewHandlers(nil) = %v, %v, want a nil handler and ds.ErrInvalid", h, err)
	}
	if h, err := NewHandlers(&fakeSummarizer{}); err != nil || h == nil {
		t.Fatalf("NewHandlers(fake) = %v, %v, want a handler", h, err)
	}
}

func TestSummarizeAnswers200ForEachType(t *testing.T) {
	cases := []struct {
		typ string
		sum ds.Summary
	}{
		{"overview", overviewSummary(t)},
		{"sections", sectionsSummary(t)},
		{"fit", fitSummary(t)},
	}
	for _, c := range cases {
		t.Run(c.typ, func(t *testing.T) {
			rec := post(newMux(t, &fakeSummarizer{sum: c.sum}), `{"target":"docs/a.md","type":"`+c.typ+`","need":"deploy"}`)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200, body %s", rec.Code, rec.Body)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", ct)
			}
			want, err := json.Marshal(c.sum)
			if err != nil || !bytes.Equal(rec.Body.Bytes(), want) {
				t.Errorf("body = %s, want the JSON of the summary %s (%v)", rec.Body, want, err)
			}
			var got map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got["type"] != c.typ {
				t.Errorf("type in the body = %v (%v), want %q", got["type"], err, c.typ)
			}
		})
	}
}

func TestRequestReachesTheService(t *testing.T) {
	f := &fakeSummarizer{sum: fitSummary(t)}
	body := `{"target":"docs/a.md","type":"fit","need":"how to deploy","lang":"pt","model_role":"fast"}`
	if rec := post(newMux(t, f), body); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	want := app.Request{Target: "docs/a.md", Type: ds.TypeFit, Need: "how to deploy", Lang: "pt", ModelRole: "fast"}
	if f.calls != 1 || f.req != want {
		t.Errorf("service got %d call(s) with %+v, want 1 call with %+v", f.calls, f.req, want)
	}
}

func TestWorkspaceIDReachesTheServiceContext(t *testing.T) {
	f := &fakeSummarizer{sum: sectionsSummary(t)}
	post(newMux(t, f), validBody)
	if id, ok := WorkspaceIDFrom(f.ctx); !ok || id != testWorkspace {
		t.Errorf("WorkspaceIDFrom(service ctx) = %q, %v, want %q", id, ok, testWorkspace)
	}
}

func TestNoHeaderGivesNoWorkspaceID(t *testing.T) {
	f := &fakeSummarizer{sum: sectionsSummary(t)}
	do(newMux(t, f), validBody, "")
	if f.calls != 1 {
		t.Fatalf("service calls = %d, want 1", f.calls)
	}
	if id, ok := WorkspaceIDFrom(f.ctx); ok || id != "" {
		t.Errorf("WorkspaceIDFrom = %q, %v: the handler must not invent an id", id, ok)
	}
}

var statusCases = []struct {
	name string
	err  error
	want int
}{
	{"sensitive source", ds.ErrSensitiveSource, http.StatusForbidden},
	{"egress denied", ds.ErrEgressDenied, http.StatusForbidden},
	{"outside workspace", ds.ErrOutsideWorkspace, http.StatusForbidden},
	{"source not found", ds.ErrSourceNotFound, http.StatusNotFound},
	{"invalid", ds.ErrInvalid, http.StatusBadRequest},
	{"unsupported type", app.ErrUnsupportedType, http.StatusBadRequest},
	{"model failed", ds.ErrModelFailed, http.StatusBadGateway},
	{"plain error", errors.New("boom"), http.StatusInternalServerError},
}

func TestErrorsMapToStatus(t *testing.T) {
	for _, c := range statusCases {
		t.Run(c.name, func(t *testing.T) {
			rec := post(newMux(t, &fakeSummarizer{err: c.err}), validBody)
			if rec.Code != c.want {
				t.Errorf("status = %d, want %d", rec.Code, c.want)
			}
			errorBody(t, rec)
		})
	}
}

func TestWrappedErrorsMapToStatus(t *testing.T) {
	for _, c := range statusCases {
		t.Run(c.name, func(t *testing.T) {
			wrapped := fmt.Errorf("docsummary: read %q: %w", "docs/a.md", fmt.Errorf("layer: %w", c.err))
			rec := post(newMux(t, &fakeSummarizer{err: wrapped}), validBody)
			if rec.Code != c.want {
				t.Errorf("status = %d, want %d", rec.Code, c.want)
			}
			errorBody(t, rec)
		})
	}
}

// An error that wraps two sentinels takes the status of the first case of the map.
func TestMixedErrorFollowsTheOrderOfTheMap(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"outside and not found", fmt.Errorf("%w %w", ds.ErrOutsideWorkspace, ds.ErrSourceNotFound), http.StatusForbidden},
		{"sensitive and invalid", fmt.Errorf("%w %w", ds.ErrInvalid, ds.ErrSensitiveSource), http.StatusForbidden},
		{"invalid and model failed", fmt.Errorf("%w %w", ds.ErrModelFailed, ds.ErrInvalid), http.StatusBadRequest},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if rec := post(newMux(t, &fakeSummarizer{err: c.err}), validBody); rec.Code != c.want {
				t.Errorf("status = %d, want %d", rec.Code, c.want)
			}
		})
	}
}

func TestClientErrorBodyCarriesTheMessage(t *testing.T) {
	err := fmt.Errorf("docsummary: read %q: %w", "app.env", ds.ErrSensitiveSource)
	rec := post(newMux(t, &fakeSummarizer{err: err}), validBody)
	if got := errorBody(t, rec); rec.Code != http.StatusForbidden || got != err.Error() {
		t.Errorf("status %d, error %q, want 403 and %q", rec.Code, got, err.Error())
	}
}

// The shared helper replaces the text of a 5xx answer, so an adapter detail does not cross the wire.
func TestServerErrorBodyHidesTheDetail(t *testing.T) {
	for _, err := range []error{fmt.Errorf("ollama at 10.0.0.9: %w", ds.ErrModelFailed), errors.New("open /srv/secret/path: boom")} {
		rec := post(newMux(t, &fakeSummarizer{err: err}), validBody)
		if rec.Code < http.StatusInternalServerError {
			t.Fatalf("status = %d, want a 5xx", rec.Code)
		}
		if got := errorBody(t, rec); strings.Contains(got, "10.0.0.9") || strings.Contains(got, "/srv/secret") {
			t.Errorf("the error body %q leaks the detail of %v", got, err)
		}
	}
}

func TestBadBodyIsBadRequest(t *testing.T) {
	cases := map[string]string{
		"malformed":         `{"target":`,
		"empty":             ``,
		"not an object":     `[1,2]`,
		"wrong field type":  `{"target":5}`,
		"second object":     `{"target":"a"}{"target":"b"}`,
		"text after object": `{"target":"a"} x`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			f := &fakeSummarizer{sum: sectionsSummary(t)}
			rec := post(newMux(t, f), body)
			if rec.Code != http.StatusBadRequest || f.calls != 0 {
				t.Errorf("status = %d, service calls = %d, want 400 and 0", rec.Code, f.calls)
			}
			errorBody(t, rec)
		})
	}
}

func TestUnknownFieldIsBadRequest(t *testing.T) {
	f := &fakeSummarizer{sum: sectionsSummary(t)}
	rec := post(newMux(t, f), `{"target":"a","type":"sections","color":"red"}`)
	if rec.Code != http.StatusBadRequest || f.calls != 0 {
		t.Fatalf("status = %d, service calls = %d, want 400 and 0", rec.Code, f.calls)
	}
	if msg := errorBody(t, rec); !strings.Contains(msg, "color") {
		t.Errorf("error %q does not name the unknown field", msg)
	}
}

// sizedBody is valid JSON of exactly n bytes, so only the size can fail it.
func sizedBody(n int) string {
	const pre, suf = `{"target":"`, `","type":"sections"}`
	return pre + strings.Repeat("a", n-len(pre)-len(suf)) + suf
}

func TestBodyAtTheLimitIsAccepted(t *testing.T) {
	f := &fakeSummarizer{sum: sectionsSummary(t)}
	body := sizedBody(maxBodyBytes)
	if len(body) != 64<<10 {
		t.Fatalf("test body has %d bytes, want 65536", len(body))
	}
	if rec := post(newMux(t, f), body); rec.Code != http.StatusOK || f.calls != 1 {
		t.Errorf("status = %d, service calls = %d, want 200 and 1", rec.Code, f.calls)
	}
}

func TestBodyOverTheLimitIsBadRequest(t *testing.T) {
	f := &fakeSummarizer{sum: sectionsSummary(t)}
	rec := post(newMux(t, f), sizedBody(maxBodyBytes+1))
	if rec.Code != http.StatusBadRequest || f.calls != 0 {
		t.Fatalf("status = %d, service calls = %d, want 400 and 0", rec.Code, f.calls)
	}
	if msg := errorBody(t, rec); !strings.Contains(msg, "larger") {
		t.Errorf("error %q does not say that the body is too large", msg)
	}
}

func TestGetIsMethodNotAllowed(t *testing.T) {
	f := &fakeSummarizer{sum: sectionsSummary(t)}
	req := httptest.NewRequest(http.MethodGet, "/tools/doc.summarize", nil)
	rec := httptest.NewRecorder()
	newMux(t, f).ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed || f.calls != 0 {
		t.Errorf("status = %d, service calls = %d, want 405 and 0", rec.Code, f.calls)
	}
}

// A zero Summary cannot be written. The status must not be 200 with a broken body.
func TestUnwritableSummaryIsServerError(t *testing.T) {
	rec := post(newMux(t, &fakeSummarizer{}), validBody)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500, body %s", rec.Code, rec.Body)
	}
	errorBody(t, rec)
}
