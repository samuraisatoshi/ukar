package memoryhttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	app "github.com/samuraisatoshi/ukar/internal/app/memoryindex"
	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

type fakeSvc struct {
	report       app.Report
	rebuild      app.Rebuild
	err          error
	auditCalls   int
	rebuildCalls int
	gotWS        string
	gotVerify    bool
	gotReq       app.RebuildRequest
}

func (f *fakeSvc) Audit(_ context.Context, ws string, verify bool) (app.Report, error) {
	f.auditCalls++
	f.gotWS, f.gotVerify = ws, verify
	return f.report, f.err
}

func (f *fakeSvc) Rebuild(_ context.Context, ws string, req app.RebuildRequest) (app.Rebuild, error) {
	f.rebuildCalls++
	f.gotWS, f.gotReq = ws, req
	return f.rebuild, f.err
}

func sampleReport() app.Report {
	return app.Report{
		Current:   app.CurrentIndex{Exists: true, SHA256: "abc123", Chars: 4000, Tokens: 1000, Lines: 60},
		Coverage:  ds.Coverage{Missing: []string{"feedback-b.md"}, Broken: []string{"gone.md"}},
		Proposed:  app.Proposal{Entries: 62, Lines: 70, Chars: 6000, Tokens: 1500, HookChars: 47, Shape: ds.ShapePlain, Runway: 11},
		Retrieval: &app.RetrievalPair{Current: 0.5, Proposed: 0.97, Checked: 62, Skipped: 1, CurrentMissing: 2},
	}
}

func server(t *testing.T, svc Service) *http.ServeMux {
	t.Helper()
	h, err := NewHandlers(svc)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	h.Register(mux)
	return mux
}

func post(mux *http.ServeMux, path, body string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func asMap(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("the body is not JSON: %v\n%s", err, rec.Body.String())
	}
	return m
}

const (
	audit   = "/tools/memory.audit"
	rebuild = "/tools/memory.index-rebuild"
	ws      = "X-Ukar-Workspace"
)

func TestNewHandlersNeedsAService(t *testing.T) {
	if _, err := NewHandlers(nil); !errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("error = %v, want ErrInvalid", err)
	}
}

func TestRegisterAttachesBothRoutesForPostOnly(t *testing.T) {
	mux := server(t, &fakeSvc{report: sampleReport()})
	for _, p := range []string{audit, rebuild} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s = %d, want 405", p, rec.Code)
		}
	}
}

func TestAuditAnswersWithNamesAndNumbers(t *testing.T) {
	svc := &fakeSvc{report: sampleReport()}
	rec := post(server(t, svc), audit, `{"verify":true}`, ws, "UKAR")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status %d, type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if svc.gotWS != "UKAR" || !svc.gotVerify {
		t.Fatalf("service got workspace %q and verify %v", svc.gotWS, svc.gotVerify)
	}
	m := asMap(t, rec)
	cur, cov, prop, ret := m["current"].(map[string]any), m["coverage"].(map[string]any), m["proposed"].(map[string]any), m["retrieval"].(map[string]any)
	if cur["version"] != "abc123" || cur["tokens"] != 1000.0 || cur["exists"] != true || prop["entries"] != 62.0 || prop["tokens"] != 1500.0 {
		t.Errorf("current = %v, proposed = %v", cur, prop)
	}
	if ret["current_top3"] != 0.5 || ret["proposed_top3"] != 0.97 || ret["checked"] != 62.0 || ret["current_missing"] != 2.0 {
		t.Errorf("retrieval = %v", ret)
	}
	if cov["missing_total"] != 1.0 || cov["missing_shown"] != 1.0 || cov["broken_total"] != 1.0 || fmt.Sprint(cov["missing"]) != "[feedback-b.md]" {
		t.Errorf("coverage = %v", cov)
	}
}

func TestAuditWithoutVerifyLeavesTheRetrievalOut(t *testing.T) {
	report := sampleReport()
	report.Retrieval = nil
	svc := &fakeSvc{report: report}
	rec := post(server(t, svc), audit, `{}`, ws, "W")
	if _, has := asMap(t, rec)["retrieval"]; rec.Code != http.StatusOK || has || svc.gotVerify {
		t.Fatalf("status %d, retrieval present %v, verify %v", rec.Code, has, svc.gotVerify)
	}
}

func TestEmptyListsAreEmptyArraysAndNotNull(t *testing.T) {
	rec := post(server(t, &fakeSvc{report: app.Report{}}), audit, `{}`, ws, "W")
	for _, want := range []string{`"missing":[]`, `"broken":[]`, `"overruns":[]`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("the body does not hold %s: %s", want, rec.Body.String())
		}
	}
}

func TestLongListsAreCappedAndCarryTheirTotal(t *testing.T) {
	var names []string
	for i := 0; i < 45; i++ {
		names = append(names, fmt.Sprintf("feedback-%02d.md", i))
	}
	report := sampleReport()
	report.Coverage = ds.Coverage{Missing: names}
	cov := asMap(t, post(server(t, &fakeSvc{report: report}), audit, `{}`, ws, "W"))["coverage"].(map[string]any)
	if got := len(cov["missing"].([]any)); got != 20 || cov["missing_shown"] != 20.0 || cov["missing_total"] != 45.0 {
		t.Fatalf("listed %d, shown %v, total %v: want 20 of 45", got, cov["missing_shown"], cov["missing_total"])
	}
}

func TestTheAnswerHoldsNoMemoryText(t *testing.T) {
	// The report has no field for text, so the answer cannot carry it. The body holds the numbers and the names of the report only.
	body := post(server(t, &fakeSvc{report: sampleReport()}), audit, `{"verify":true}`, ws, "W").Body.String()
	for _, banned := range []string{"opening", "description", "- ["} {
		if strings.Contains(body, banned) {
			t.Errorf("the body holds %q: %s", banned, body)
		}
	}
}

func TestRequestsWithAPathOrAnUnknownFieldAreRefused(t *testing.T) {
	for _, tc := range []struct{ route, body string }{
		{audit, `{"path":"/etc"}`}, {audit, `{"verify":true,"memory_dir":"/x"}`},
		{rebuild, `{"path":"/etc"}`}, {rebuild, `{"confirm":true,"archive_dir":"/x"}`},
	} {
		svc := &fakeSvc{}
		rec := post(server(t, svc), tc.route, tc.body, ws, "W")
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid JSON body") || svc.auditCalls+svc.rebuildCalls != 0 {
			t.Errorf("%s %s: status %d, body %s, calls %d", tc.route, tc.body, rec.Code, rec.Body.String(), svc.auditCalls+svc.rebuildCalls)
		}
	}
}

func TestBadBodiesAreRefused(t *testing.T) {
	big := `{"verify":true,"x":"` + strings.Repeat("a", 70<<10) + `"}`
	for name, tc := range map[string]struct{ body, want string }{
		"not JSON":     {`nope`, "invalid JSON body"},
		"empty body":   {``, "invalid JSON body"},
		"wrong type":   {`{"verify":"yes"}`, "invalid JSON body"},
		"two objects":  {`{} {}`, "data after the request object"},
		"over 64 KiB":  {big, "larger than 65536 bytes"},
		"a JSON array": {`[]`, "invalid JSON body"},
	} {
		for _, route := range []string{audit, rebuild} {
			svc := &fakeSvc{}
			rec := post(server(t, svc), route, tc.body, ws, "W")
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) || svc.auditCalls+svc.rebuildCalls != 0 {
				t.Errorf("%s on %s: status %d, body %.120s", name, route, rec.Code, rec.Body.String())
			}
		}
	}
}

func TestARequestWithNoWorkspaceIsRefused(t *testing.T) {
	for _, route := range []string{audit, rebuild} {
		svc := &fakeSvc{}
		for _, h := range [][]string{nil, {ws, "   "}} {
			rec := post(server(t, svc), route, `{}`, h...)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "X-Ukar-Workspace") || svc.auditCalls+svc.rebuildCalls != 0 {
				t.Errorf("%s %v: status %d, body %s", route, h, rec.Code, rec.Body.String())
			}
		}
	}
}

func TestRebuildWithoutConfirmIsADryRunAndPassesTheSharesOn(t *testing.T) {
	svc := &fakeSvc{rebuild: app.Rebuild{Report: sampleReport(), Gates: []string{"the retrieval of the proposed index is 83%, the minimum is 90%"}}}
	rec := post(server(t, svc), rebuild, `{"min_top3":0.8,"max_drop":0.1}`, ws, "W")
	m := asMap(t, rec)
	if rec.Code != http.StatusOK || m["mode"] != "dry_run" || m["gates_pass"] != false || fmt.Sprint(m["gates"]) != "[the retrieval of the proposed index is 83%, the minimum is 90%]" {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body.String())
	}
	if svc.gotReq.Confirm || svc.gotReq.MinTop3 != 0.8 || svc.gotReq.MaxDrop == nil || *svc.gotReq.MaxDrop != 0.1 {
		t.Fatalf("the service got %+v", svc.gotReq)
	}
	if _, has := m["receipt"]; has {
		t.Fatal("a dry run has no receipt")
	}
}

func TestRebuildDefaultsLeaveTheSharesToTheService(t *testing.T) {
	svc := &fakeSvc{rebuild: app.Rebuild{Report: sampleReport()}}
	rec := post(server(t, svc), rebuild, `{}`, ws, "W")
	m := asMap(t, rec)
	if svc.gotReq.MinTop3 != 0 || svc.gotReq.MaxDrop != nil || svc.gotReq.Confirm || m["gates_pass"] != true || m["mode"] != "dry_run" {
		t.Fatalf("request to the service %+v, body %s", svc.gotReq, rec.Body.String())
	}
}

func TestRebuildWithConfirmGivesTheReceipt(t *testing.T) {
	rc := ds.Receipt{BackupPath: "/h/memory-archive/2026-12-01/MEMORY-150405.md", BackupSHA256: "b", NewSHA256: "n", Bytes: 6000}
	svc := &fakeSvc{rebuild: app.Rebuild{Report: sampleReport(), Applied: true, Receipt: &rc}}
	rec := post(server(t, svc), rebuild, `{"confirm":true}`, ws, "W")
	m := asMap(t, rec)
	receipt, _ := m["receipt"].(map[string]any)
	if rec.Code != http.StatusOK || m["mode"] != "applied" || !svc.gotReq.Confirm || receipt["backup_path"] != rc.BackupPath || receipt["backup_sha256"] != "b" || receipt["new_sha256"] != "n" || receipt["bytes"] != 6000.0 {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body.String())
	}
}

func TestRebuildOfAnIndexThatIsAlreadyRightSaysUnchanged(t *testing.T) {
	rec := post(server(t, &fakeSvc{rebuild: app.Rebuild{Report: sampleReport(), Unchanged: true}}), rebuild, `{"confirm":true}`, ws, "W")
	if m := asMap(t, rec); rec.Code != http.StatusOK || m["mode"] != "unchanged" {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body.String())
	}
}

func TestARefusalOfTheGatesIsA409WithTheReasonAndTheNumbers(t *testing.T) {
	gate := "the retrieval of the proposed index is 83%, the minimum is 90%"
	svc := &fakeSvc{rebuild: app.Rebuild{Report: sampleReport(), Gates: []string{gate}}, err: fmt.Errorf("%w: %s", ds.ErrRefused, gate)}
	rec := post(server(t, svc), rebuild, `{"confirm":true}`, ws, "W")
	m := asMap(t, rec)
	if rec.Code != http.StatusConflict || m["mode"] != "refused" || m["error"] == nil || fmt.Sprint(m["gates"]) != "["+gate+"]" || m["report"] == nil {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body.String())
	}
	if ret := m["report"].(map[string]any)["retrieval"].(map[string]any); ret["proposed_top3"] != 0.97 {
		t.Fatalf("the numbers are not in the answer: %v", ret)
	}
}

func TestAChangedIndexIsA409WithAConflictMode(t *testing.T) {
	svc := &fakeSvc{rebuild: app.Rebuild{Report: sampleReport()}, err: fmt.Errorf("memoryindex: replace the index: %w: the index on disk has version 1 and the plan used 2", ds.ErrConflict)}
	rec := post(server(t, svc), rebuild, `{"confirm":true}`, ws, "W")
	if m := asMap(t, rec); rec.Code != http.StatusConflict || m["mode"] != "conflict" || !strings.Contains(fmt.Sprint(m["error"]), "version") {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body.String())
	}
}

func TestErrorsOfTheServiceMapToStatuses(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"invalid":            {fmt.Errorf("%w: min_top3 is a share", ds.ErrInvalid), 400},
		"outside projects":   {fmt.Errorf("%w: a link", ds.ErrOutsideProjects), 403},
		"not local":          {fmt.Errorf("%w: https://example.com", ds.ErrNotLocal), 403},
		"no memory":          {fmt.Errorf("%w: no folder", ds.ErrNoMemory), 404},
		"model failed":       {fmt.Errorf("%w: embed: boom", ds.ErrModelFailed), 502},
		"unknown":            {errors.New("disk gone"), 500},
		"refused local only": {fmt.Errorf("%w: embed: %w", ds.ErrModelFailed, ds.ErrNotLocal), 403},
	} {
		for _, route := range []string{audit, rebuild} {
			rec := post(server(t, &fakeSvc{err: tc.err}), route, `{}`, ws, "W")
			if rec.Code != tc.want {
				t.Errorf("%s on %s: status %d, want %d (%s)", name, route, rec.Code, tc.want, rec.Body.String())
			}
		}
	}
}

func TestAServerFailureNeverShowsItsDetail(t *testing.T) {
	for _, err := range []error{errors.New("open /Users/me/.claude/secret: denied"), fmt.Errorf("%w: call http://localhost:11434: connection refused", ds.ErrModelFailed)} {
		rec := post(server(t, &fakeSvc{err: err}), audit, `{}`, ws, "W")
		body := rec.Body.String()
		if rec.Code < 500 || strings.Contains(body, "/Users") || strings.Contains(body, "11434") || strings.Contains(body, "boom") {
			t.Errorf("status %d, body %s: a 5xx must not carry the detail", rec.Code, body)
		}
	}
	rec := post(server(t, &fakeSvc{err: fmt.Errorf("%w: x", ds.ErrModelFailed)}), audit, `{}`, ws, "W")
	if !strings.Contains(rec.Body.String(), "Ollama") {
		t.Fatalf("a 502 must say what to check: %s", rec.Body.String())
	}
}
