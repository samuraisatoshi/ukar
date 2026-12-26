package vaulthttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/formalspec"
	"github.com/samuraisatoshi/ukar/internal/infra/tlcrs"
)

// TestCommandContext_TimeoutDetection_ViaCtxErr documents and guards the
// review-tlc-async-tool discovery: exec.CommandContext kills a timed-out
// process with SIGKILL, which surfaces as a plain *exec.ExitError — NOT
// wrapped context.DeadlineExceeded — so errors.Is(runErr, context.
// DeadlineExceeded) is dead code on this os/exec implementation. ctx.Err()
// is the only reliable signal, which is what handleTLCRun's run goroutine
// checks (before its deferred cancel() fires). If a future Go version starts
// wrapping the deadline into runErr, this test's errors.Is assertion below
// would need updating — it exists precisely so that change wouldn't go
// unnoticed.
func TestCommandContext_TimeoutDetection_ViaCtxErr(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sleep", "2")
	_, runErr := cmd.CombinedOutput()
	if runErr == nil {
		t.Fatal("expected an error from a process killed by context timeout")
	}
	if ctx.Err() == nil {
		t.Fatal("expected ctx.Err() to reflect the expired deadline")
	}
	if errors.Is(runErr, context.DeadlineExceeded) {
		t.Fatal("errors.Is(runErr, context.DeadlineExceeded) now matches — the os/exec behavior this fix relies on may have changed; re-verify whether ctx.Err() is still the only reliable signal")
	}
}

// TestRunTLCJob_TimeoutProducesDistinctErrorMessage runs the real call site with a stub engine.
// A stub that sleeps past the timeout must give an error that says timed out.
func TestRunTLCJob_TimeoutProducesDistinctErrorMessage(t *testing.T) {
	job := newTLCJob()
	runTLCJob(job, fakeEngine(t, "exec sleep 5"), fakeCheckReq(t, 200*time.Millisecond))
	status, _, errMsg, _, _, _ := job.snapshot()
	if status != "failed" {
		t.Fatalf("status = %q, want failed", status)
	}
	if !strings.Contains(errMsg, "timed out") {
		t.Fatalf("errMsg = %q, want it to mention a timeout", errMsg)
	}
}

// TestRunTLCJob_NonTimeoutErrorNotMislabeled checks that a plain non-zero exit is never called a timeout.
func TestRunTLCJob_NonTimeoutErrorNotMislabeled(t *testing.T) {
	job := newTLCJob()
	runTLCJob(job, fakeEngine(t, "exit 1"), fakeCheckReq(t, 5*time.Second))
	status, _, errMsg, _, _, _ := job.snapshot()
	if status != "failed" {
		t.Fatalf("status = %q, want failed", status)
	}
	if strings.Contains(errMsg, "timed out") {
		t.Fatalf("errMsg = %q, a plain exit-1 failure must not be mislabeled as a timeout", errMsg)
	}
}

// TestRunTLCJob_EngineTimeLimitIsATimeout checks that the exit 4 time limit of tlc-rs reads as a timeout.
func TestRunTLCJob_EngineTimeLimitIsATimeout(t *testing.T) {
	body := "echo 'Error: tlc-rs stopped: the time limit of 1 seconds was reached (1 seconds elapsed).'\nexit 4"
	job := newTLCJob()
	runTLCJob(job, fakeEngine(t, body), fakeCheckReq(t, 5*time.Second))
	status, _, errMsg, _, _, _ := job.snapshot()
	if status != "failed" || !strings.Contains(errMsg, "timed out") {
		t.Fatalf("status = %q errMsg = %q, want failed with a timeout message", status, errMsg)
	}
}

// TestRunTLCJob_MissingEngineFailsTheJobWithTheInstallText checks that no verdict is invented.
func TestRunTLCJob_MissingEngineFailsTheJobWithTheInstallText(t *testing.T) {
	job := newTLCJob()
	runTLCJob(job, tlcrs.NewRunner(filepath.Join(t.TempDir(), "absent")), fakeCheckReq(t, time.Second))
	status, _, errMsg, valid, _, _ := job.snapshot()
	if status != "failed" || valid || !strings.Contains(errMsg, tlcrs.EnvBin) {
		t.Fatalf("status = %q valid = %v errMsg = %q", status, valid, errMsg)
	}
}

func TestResolveRepoPath_PathTraversal_Rejected(t *testing.T) {
	cases := []string{
		"../../../../etc/passwd",
		"/etc/passwd",
		"scripts/../../../../etc/passwd",
	}
	for _, c := range cases {
		if _, err := resolveRepoPath(c); err == nil {
			t.Fatalf("resolveRepoPath(%q): expected error, got nil (path traversal not rejected)", c)
		}
	}
}

func TestResolveRepoPath_WithinRepo_Accepted(t *testing.T) {
	got, err := resolveRepoPath("internal/infra/httpapi/vault/testdata/simple_counter/spec.tla")
	if err != nil {
		t.Fatalf("resolveRepoPath: unexpected error: %v", err)
	}
	if !strings.HasSuffix(got, "spec.tla") {
		t.Fatalf("resolveRepoPath: got %q, expected a path ending in spec.tla", got)
	}
}

func TestResolveExistingFile_WrongExtension_Rejected(t *testing.T) {
	if _, err := resolveExistingFile("internal/infra/httpapi/vault/testdata/simple_counter/report.md", ".tla"); err == nil {
		t.Fatal("resolveExistingFile: expected error for wrong extension, got nil")
	}
}

func TestResolveExistingFile_Directory_Rejected(t *testing.T) {
	// A directory without the wanted suffix is already caught by the
	// extension check; to isolate the IsDir() branch specifically, create a
	// real directory INSIDE repoRoot that ends in ".tla" so only the
	// directory check can reject it.
	dir, err := os.MkdirTemp(repoRoot, "tlctest-*.tla")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer os.RemoveAll(dir)
	rel, err := filepath.Rel(repoRoot, dir)
	if err != nil {
		t.Fatalf("filepath.Rel: %v", err)
	}
	if _, err := resolveExistingFile(rel, ".tla"); err == nil {
		t.Fatal("resolveExistingFile: expected error for a directory ending in .tla, got nil")
	}
}

func TestResolveExistingFile_ValidFile_Accepted(t *testing.T) {
	got, err := resolveExistingFile("internal/infra/httpapi/vault/testdata/simple_counter/spec.tla", ".tla")
	if err != nil {
		t.Fatalf("resolveExistingFile: unexpected error: %v", err)
	}
	if !strings.HasSuffix(got, "spec.tla") {
		t.Fatalf("resolveExistingFile: got %q, expected a path ending in spec.tla", got)
	}
}

// TestWithTLCSlot_BoundsConcurrency exercises the REAL tlcSlots channel and
// withTLCSlot function used by handleTLCRun's run goroutine, oversubscribing
// it (tlcMaxConcurrent+2 concurrent callers) and tracking peak concurrent
// executions via atomics. This proves mutual exclusion behaviorally — unlike
// asserting cap(tlcSlots)==tlcMaxConcurrent, which is a property of make()
// and stays true even if the acquire/release lines are deleted from the
// call site entirely (review-tlc-async-tool: that exact mutation survived
// the R1 fix).
func TestWithTLCSlot_BoundsConcurrency(t *testing.T) {
	var current, peak int32
	var wg sync.WaitGroup
	n := tlcMaxConcurrent + 2
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			withTLCSlot(func() {
				c := atomic.AddInt32(&current, 1)
				for {
					p := atomic.LoadInt32(&peak)
					if c <= p || atomic.CompareAndSwapInt32(&peak, p, c) {
						break
					}
				}
				time.Sleep(50 * time.Millisecond)
				atomic.AddInt32(&current, -1)
			})
		}()
	}
	wg.Wait()
	if peak > int32(tlcMaxConcurrent) {
		t.Fatalf("peak concurrent executions = %d, want <= %d (tlcMaxConcurrent) — withTLCSlot did not enforce the bound", peak, tlcMaxConcurrent)
	}
	if peak < 1 {
		t.Fatal("peak = 0, withTLCSlot never ran fn")
	}
}

func TestResolveTimeout(t *testing.T) {
	cases := []struct {
		name string
		in   int
		want time.Duration
	}{
		{"zero uses default", 0, tlcDefaultTimeout},
		{"negative uses default", -5, tlcDefaultTimeout},
		{"below floor clamps up", 1, tlcMinTimeout},
		{"within range passes through", 60, 60 * time.Second},
		{"above ceiling clamps down", 99999, tlcMaxTimeout},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := resolveTimeout(c.in); got != c.want {
				t.Fatalf("resolveTimeout(%d) = %s, want %s", c.in, got, c.want)
			}
		})
	}
}

func TestHandleTLCRun_MissingSpecPath_400(t *testing.T) {
	h := NewFormalSpecHandlers(nil)
	req := httptest.NewRequest(http.MethodPost, "/tools/formal-spec.tlc-run", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	h.handleTLCRun(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHandleTLCRun_SpecNotFound_400(t *testing.T) {
	h := NewFormalSpecHandlers(nil)
	body := `{"spec_path":"internal/infra/httpapi/vault/testdata/simple_counter/does-not-exist.tla"}`
	req := httptest.NewRequest(http.MethodPost, "/tools/formal-spec.tlc-run", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.handleTLCRun(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

// TestHandleTLCRun_PathTraversal_400_NeverExecs exercises the handler's full
// input-validation chain (resolveExistingFile: extension + resolveRepoPath)
// with a payload that both fails the extension check AND, if that check were
// ever removed, would still be rejected by resolveRepoPath because it
// resolves to a real file (/etc/passwd) outside repoRoot. The traversal
// guard itself is unit-tested (and mutation-verified) in isolation by
// TestResolveRepoPath_PathTraversal_Rejected; this test guards the handler
// wiring, i.e. that a bad path never reaches exec.CommandContext.
func TestHandleTLCRun_PathTraversal_400_NeverExecs(t *testing.T) {
	h := NewFormalSpecHandlers(nil)
	body := `{"spec_path":"../../../../../../../../../../etc/passwd"}`
	req := httptest.NewRequest(http.MethodPost, "/tools/formal-spec.tlc-run", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.handleTLCRun(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (path traversal must be rejected before exec)", rec.Code)
	}
}

func TestHandleTLCStatus_MissingJobID_400(t *testing.T) {
	h := NewFormalSpecHandlers(nil)
	req := httptest.NewRequest(http.MethodPost, "/tools/formal-spec.tlc-status", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	h.handleTLCStatus(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHandleTLCStatus_NotFound_404(t *testing.T) {
	h := NewFormalSpecHandlers(nil)
	req := httptest.NewRequest(http.MethodPost, "/tools/formal-spec.tlc-status", strings.NewReader(`{"job_id":"tlc-nonexistent"}`))
	rec := httptest.NewRecorder()
	h.handleTLCStatus(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

// realEngine returns the real tlc-rs runner and skips the test when the binary is absent.
// With UKAR_TLC_RS_REQUIRED=1 a missing binary fails the test.
func realEngine(t *testing.T) formalspec.ModelChecker {
	t.Helper()
	r := tlcrs.NewRunner(os.Getenv(tlcrs.EnvBin))
	if _, err := r.Engine(); err != nil {
		if os.Getenv("UKAR_TLC_RS_REQUIRED") == "1" {
			t.Fatalf("tlc-rs is required: %v", err)
		}
		t.Skipf("tlc-rs is not available: %v", err)
	}
	return r
}

// fakeEngine builds a tlc-rs stub. The call -h gives the pinned release line. Any other call runs body.
func fakeEngine(t *testing.T, body string) formalspec.ModelChecker {
	t.Helper()
	p := filepath.Join(t.TempDir(), "tlc-rs")
	script := "#!/bin/sh\nif [ \"$1\" = \"-h\" ]; then\n  echo 'seal: sha256:00 topic:general release:tlc-rs " + tlcrs.MinVersion + "'\n  exit 0\nfi\n" + body + "\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake engine: %v", err)
	}
	r := tlcrs.NewRunner(p)
	r.Grace = 0
	return r
}

func fakeCheckReq(t *testing.T, timeout time.Duration) formalspec.CheckRequest {
	t.Helper()
	spec := filepath.Join(t.TempDir(), "spec.tla")
	if err := os.WriteFile(spec, []byte("---- MODULE spec ----\n====\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return formalspec.CheckRequest{SpecPath: spec, Timeout: timeout}
}

const (
	fakeOKBody = "echo 'Model checking completed. No error has been found.'\nexit 0"
	cd669Body  = `{"spec_path":"internal/infra/httpapi/vault/testdata/simple_counter/spec.tla","config_path":"internal/infra/httpapi/vault/testdata/simple_counter/spec.cfg"}`
)

func postTLCRun(h *FormalSpecHandlers, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.handleTLCRun(rec, httptest.NewRequest(http.MethodPost, "/tools/formal-spec.tlc-run", strings.NewReader(body)))
	return rec
}

// startAndPoll starts a job and waits until it leaves the running state. It returns the status body.
func startAndPoll(t *testing.T, h *FormalSpecHandlers) map[string]any {
	t.Helper()
	rec := postTLCRun(h, cd669Body)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("tlc-run status = %d, body = %s, want 202", rec.Code, rec.Body.String())
	}
	var run struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &run); err != nil || run.JobID == "" {
		t.Fatalf("tlc-run answer: %v %s", err, rec.Body.String())
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		srec := httptest.NewRecorder()
		h.handleTLCStatus(srec, httptest.NewRequest(http.MethodPost, "/tools/formal-spec.tlc-status", strings.NewReader(`{"job_id":"`+run.JobID+`"}`)))
		var body map[string]any
		if err := json.Unmarshal(srec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode status: %v", err)
		}
		if body["status"] != "running" {
			return body
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the job did not finish in time")
	return nil
}

func TestHandleTLCRun_NoEngineConfigured_424(t *testing.T) {
	rec := postTLCRun(NewFormalSpecHandlers(nil), cd669Body)
	if rec.Code != http.StatusFailedDependency {
		t.Fatalf("status = %d, want 424", rec.Code)
	}
}

func TestHandleTLCRun_MissingBinary_424NamesTheEnvVar(t *testing.T) {
	h := NewFormalSpecHandlers(tlcrs.NewRunner(filepath.Join(t.TempDir(), "absent")))
	rec := postTLCRun(h, cd669Body)
	if rec.Code != http.StatusFailedDependency || !strings.Contains(rec.Body.String(), tlcrs.EnvBin) {
		t.Fatalf("status = %d, body = %s, want 424 that names %s", rec.Code, rec.Body.String(), tlcrs.EnvBin)
	}
}

func TestHandleTLCRun_BadPathStill400BeforeTheEngineCheck(t *testing.T) {
	rec := postTLCRun(NewFormalSpecHandlers(nil), `{"spec_path":"../../etc/passwd"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHandleTLCRun_StubEngine_ValidRunReportsClassAndEngine(t *testing.T) {
	h := NewFormalSpecHandlers(fakeEngine(t, fakeOKBody))
	st := startAndPoll(t, h)
	engine, _ := st["engine"].(map[string]any)
	if st["status"] != "done" || st["valid"] != true || st["result_class"] != "ok" || engine["version"] != tlcrs.MinVersion {
		t.Fatalf("status body = %v", st)
	}
}

func TestHandleTLCRun_StubEngine_ViolationStaysFailedAndGivesTheClass(t *testing.T) {
	h := NewFormalSpecHandlers(fakeEngine(t, "echo 'Error: Invariant X is violated.'\nexit 12"))
	st := startAndPoll(t, h)
	errText, _ := st["error"].(string)
	if st["status"] != "failed" || st["valid"] != false || st["result_class"] != "invariant" || !strings.Contains(errText, "exit 12") {
		t.Fatalf("status body = %v", st)
	}
}

func TestHandleTLCStatus_RunningJobHasNoResultClassYet(t *testing.T) {
	job := newTLCJob()
	tlcJobs.Store("tlc-running-probe", job)
	defer tlcJobs.Delete("tlc-running-probe")
	rec := httptest.NewRecorder()
	NewFormalSpecHandlers(nil).handleTLCStatus(rec, httptest.NewRequest(http.MethodPost, "/tools/formal-spec.tlc-status", strings.NewReader(`{"job_id":"tlc-running-probe"}`)))
	if strings.Contains(rec.Body.String(), "result_class") {
		t.Fatalf("a running job must not report a result class: %s", rec.Body.String())
	}
}

// TestHandleTLCRun_RealSpec_CD669_CompletesWithValidTrue runs the real tlc-rs binary on the spec CD-669.
func TestHandleTLCRun_RealSpec_CD669_CompletesWithValidTrue(t *testing.T) {
	h := NewFormalSpecHandlers(realEngine(t))

	body := `{"spec_path":"internal/infra/httpapi/vault/testdata/simple_counter/spec.tla","config_path":"internal/infra/httpapi/vault/testdata/simple_counter/spec.cfg","timeout_seconds":60}`
	req := httptest.NewRequest(http.MethodPost, "/tools/formal-spec.tlc-run", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.handleTLCRun(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("tlc-run status = %d, body = %s, want 202", rec.Code, rec.Body.String())
	}
	var runResp struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &runResp); err != nil {
		t.Fatalf("decode tlc-run response: %v", err)
	}
	if runResp.JobID == "" {
		t.Fatal("tlc-run: empty job_id")
	}

	deadline := time.Now().Add(45 * time.Second)
	var statusResp struct {
		Status string `json:"status"`
		Valid  bool   `json:"valid"`
		Output string `json:"output"`
		Error  string `json:"error"`
	}
	for time.Now().Before(deadline) {
		statusBody := `{"job_id":"` + runResp.JobID + `"}`
		statusReq := httptest.NewRequest(http.MethodPost, "/tools/formal-spec.tlc-status", strings.NewReader(statusBody))
		statusRec := httptest.NewRecorder()
		h.handleTLCStatus(statusRec, statusReq)
		if statusRec.Code != http.StatusOK {
			t.Fatalf("tlc-status status = %d, body = %s, want 200", statusRec.Code, statusRec.Body.String())
		}
		if err := json.Unmarshal(statusRec.Body.Bytes(), &statusResp); err != nil {
			t.Fatalf("decode tlc-status response: %v", err)
		}
		if statusResp.Status != "running" {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}

	if statusResp.Status != "done" {
		t.Fatalf("job did not complete in time: status=%s error=%s output=%s", statusResp.Status, statusResp.Error, statusResp.Output)
	}
	if !statusResp.Valid {
		t.Fatalf("expected valid=true for CD-669/spec.tla, got false — output: %s", statusResp.Output)
	}
}

// TestHandleTLCRun_DurationExcludesQueueWait saturates both concurrency
// slots manually (simulating two other jobs already running), submits a
// real run that must queue behind them for queueWait before executing, and
// asserts the reported duration_ms reflects only execution time — not
// execution+queue-wait (review-tlc-async-tool: a real bug introduced by the
// R1 concurrency-limit fix, since createdAt/startedAt was captured before
// slot acquisition but used to compute duration_ms).
func TestHandleTLCRun_DurationExcludesQueueWait(t *testing.T) {
	engine := realEngine(t)

	tlcSlots <- struct{}{}
	tlcSlots <- struct{}{}
	// Generous margin: under `go test ./...` across the whole repo (many
	// packages' test binaries competing for CPU), CD-669's normally ~1s
	// execution can slow down noticeably. queueWait=6s + a 60%-of-queueWait
	// threshold below still leaves ~3.6s of execution headroom while
	// remaining strictly tighter than queueWait, so a reintroduced
	// queue-time-included bug is still caught unambiguously.
	const queueWait = 6 * time.Second
	go func() {
		time.Sleep(queueWait)
		<-tlcSlots
		<-tlcSlots
	}()

	h := NewFormalSpecHandlers(engine)
	body := `{"spec_path":"internal/infra/httpapi/vault/testdata/simple_counter/spec.tla","config_path":"internal/infra/httpapi/vault/testdata/simple_counter/spec.cfg","timeout_seconds":60}`
	req := httptest.NewRequest(http.MethodPost, "/tools/formal-spec.tlc-run", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.handleTLCRun(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("tlc-run status = %d, body = %s, want 202", rec.Code, rec.Body.String())
	}
	var runResp struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &runResp); err != nil {
		t.Fatalf("decode tlc-run response: %v", err)
	}

	deadline := time.Now().Add(queueWait + 30*time.Second)
	var statusResp struct {
		Status     string `json:"status"`
		DurationMs int64  `json:"duration_ms"`
	}
	for time.Now().Before(deadline) {
		statusBody := `{"job_id":"` + runResp.JobID + `"}`
		statusReq := httptest.NewRequest(http.MethodPost, "/tools/formal-spec.tlc-status", strings.NewReader(statusBody))
		statusRec := httptest.NewRecorder()
		h.handleTLCStatus(statusRec, statusReq)
		if err := json.Unmarshal(statusRec.Body.Bytes(), &statusResp); err != nil {
			t.Fatalf("decode tlc-status response: %v", err)
		}
		if statusResp.Status != "running" {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}

	if statusResp.Status != "done" {
		t.Fatalf("job did not complete in time: status=%s", statusResp.Status)
	}
	// The job queued for ~queueWait behind the two saturated slots before its
	// own execution (well under 1s for CD-669/spec.tla in a quiet environment)
	// could even start. If duration_ms included the queue wait, it would be
	// close to or over queueWait; a correct implementation reports only
	// execution time. threshold gives generous headroom for slow/loaded
	// machines while staying strictly under queueWait.
	threshold := queueWait.Milliseconds() * 3 / 5
	if statusResp.DurationMs >= threshold {
		t.Fatalf("duration_ms = %d, expected under %dms (60%% of queueWait=%dms) — execution-only, not queue+execution", statusResp.DurationMs, threshold, queueWait.Milliseconds())
	}
}
