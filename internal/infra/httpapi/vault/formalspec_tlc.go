package vaulthttp

// formal-spec.tlc-run and formal-spec.tlc-status: async wrapper around the
// ModelChecker port (tlc-rs). Spec: CD-TLC-RS-NATIVE.

import (
	"context"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/formalspec"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// repoRoot is the UKAR repo root (where go.mod lives), set once at start.
// The formal specs are in this repo, so the root is static.
var repoRoot string

func init() {
	repoRoot = findRepoRoot()
}

// findRepoRoot walks up from the working directory looking for go.mod, so
// repoRoot resolves correctly both when ukar-core runs from the repo root
// (production) and when `go test` runs with cwd set to this package's own
// directory (os.Getwd() alone would resolve to .../internal/infra/httpapi/vault
// in the latter case, breaking every path built from it).
func findRepoRoot() string {
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	dir := wd
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return wd // reached filesystem root without finding go.mod; fall back
		}
		dir = parent
	}
}

const (
	tlcDefaultTimeout = 10 * time.Minute
	tlcMinTimeout     = 10 * time.Second
	tlcMaxTimeout     = 30 * time.Minute
	tlcJobMaxAge      = 24 * time.Hour
	// tlcMaxConcurrent bounds the engine processes that run at once.
	// Each run has its own memory. Too many runs can exhaust the host.
	tlcMaxConcurrent = 2
)

// tlcSlots limits concurrent TLC2 executions to tlcMaxConcurrent. Acquired
// and released only via withTLCSlot.
var tlcSlots = make(chan struct{}, tlcMaxConcurrent)

// withTLCSlot runs fn while holding one of tlcMaxConcurrent execution slots,
// blocking until one is free. Extracted into its own function (rather than
// two bare channel ops inlined in the run goroutine) so the mutual-exclusion
// behavior can be tested directly — asserting cap(tlcSlots) alone proves
// nothing about whether the acquire/release is actually wired into the run
// path (review-tlc-async-tool: that exact mutation survived the first round
// of fixes).
func withTLCSlot(fn func()) {
	tlcSlots <- struct{}{}
	defer func() { <-tlcSlots }()
	fn()
}

// resolveTimeout clamps seconds into [tlcMinTimeout, tlcMaxTimeout]; seconds
// <= 0 means "use tlcDefaultTimeout". Extracted into a pure function so the
// floor/ceiling clamping is independently testable — a table test proves the
// behavior, where asserting a constant's value does not (review-tlc-async-
// tool: the inline clamp's removal previously survived undetected).
func resolveTimeout(seconds int) time.Duration {
	if seconds <= 0 {
		return tlcDefaultTimeout
	}
	d := time.Duration(seconds) * time.Second
	if d < tlcMinTimeout {
		return tlcMinTimeout
	}
	if d > tlcMaxTimeout {
		return tlcMaxTimeout
	}
	return d
}

// tlcJob tracks the state of an async TLC model-checking run. All fields are
// guarded by mu — read from handleTLCStatus/pruneTLCJobs, written from the
// run goroutine; unsynchronized access was a confirmed data race (review-tlc-
// async-tool finding, Critical — reproduced with `go test -race`).
//
// createdAt is set at job creation (before any concurrency-slot queueing) and
// is used only by pruneTLCJobs to age out old entries. It is deliberately
// NOT used for duration_ms: a job queued behind tlcMaxConcurrent other runs
// would otherwise report queue-wait time as if it were execution time (a
// review-tlc-async-tool finding introduced by the R1 concurrency-limit fix)
// — durationMs is computed from the execStart passed into finish(), captured
// after the slot is acquired.
type tlcJob struct {
	mu          sync.Mutex
	status      string // running | done | failed
	output      string
	errMsg      string
	valid       bool
	durationMs  int64
	createdAt   time.Time
	resultClass formalspec.ResultClass
	engine      formalspec.EngineInfo
}

func newTLCJob() *tlcJob {
	return &tlcJob{status: "running", createdAt: time.Now()}
}

// finish records the outcome of a completed run. execStart must be the time
// execution actually began (post slot-acquisition), not job creation time.
// timedOut distinguishes "TLC was killed because it exceeded its deadline"
// from other failures — callers must pass ctx.Err() != nil, NOT
// errors.Is(runErr, context.DeadlineExceeded): os/exec's CommandContext kills
// the process with SIGKILL on timeout, which surfaces as a plain *exec.
// ExitError ("signal: killed"), not a wrapped context.DeadlineExceeded — the
// errors.Is check was dead code (review-tlc-async-tool finding, confirmed by
// direct probe against the real os/exec behavior on go1.26).
func (j *tlcJob) finish(execStart time.Time, output string, valid bool, runErr error, timedOut bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.durationMs = time.Since(execStart).Milliseconds()
	j.output = output
	if runErr != nil {
		j.status = "failed"
		if timedOut {
			j.errMsg = fmt.Sprintf("tlc timed out after %s", time.Since(execStart).Round(time.Millisecond))
		} else {
			j.errMsg = runErr.Error()
		}
		return
	}
	j.valid = valid
	j.status = "done"
}

// snapshot returns a race-free copy of the job's current state — used by
// handleTLCStatus and pruneTLCJobs.
func (j *tlcJob) snapshot() (status, output, errMsg string, valid bool, durationMs int64, createdAt time.Time) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.status, j.output, j.errMsg, j.valid, j.durationMs, j.createdAt
}

// setResult records the result class and the engine of the run.
func (j *tlcJob) setResult(class formalspec.ResultClass, engine formalspec.EngineInfo) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.resultClass, j.engine = class, engine
}

// result returns the result class and the engine. The class is empty until the run ends.
func (j *tlcJob) result() (formalspec.ResultClass, formalspec.EngineInfo) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.resultClass, j.engine
}

var tlcJobs sync.Map // map[string]*tlcJob

type tlcRunReq struct {
	SpecPath       string `json:"spec_path"`
	ConfigPath     string `json:"config_path,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}

type tlcStatusReq struct {
	JobID string `json:"job_id"`
}

// RegisterTLC attaches the async TLC endpoints to mux. Kept separate from
// Register (formalspec.go) so the lightweight-checker and real-TLC2 surfaces
// stay independently readable.
func (h *FormalSpecHandlers) RegisterTLC(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/formal-spec.tlc-run", h.handleTLCRun)
	mux.HandleFunc("POST /tools/formal-spec.tlc-status", h.handleTLCStatus)
}

// runTLCJob runs the engine under a slot and records the outcome on job.
// The adapter owns the timeout. The job maps the verdict to status and valid.
func runTLCJob(job *tlcJob, mc formalspec.ModelChecker, req formalspec.CheckRequest) {
	withTLCSlot(func() {
		execStart := time.Now()
		res, err := mc.Check(context.Background(), req)
		job.setResult(res.Class, res.Engine)
		if err == nil && res.ExitCode != 0 {
			err = fmt.Errorf("%s exit %d: %s", res.Engine.Name, res.ExitCode, res.Class)
		}
		job.finish(execStart, res.Output, res.Valid, err, res.TimedOut)
	})
}

// handleTLCRun checks the paths against the repo root, then starts the engine in a goroutine.
// It answers 424 with the install text when the engine is missing, and 202 with a job_id otherwise.
func (h *FormalSpecHandlers) handleTLCRun(w http.ResponseWriter, r *http.Request) {
	var req tlcRunReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.SpecPath == "" {
		httputil.WriteError(w, http.StatusBadRequest, "spec_path is required")
		return
	}

	root := repoRoot
	if h.wsRoot != nil {
		if ws := strings.TrimSpace(r.Header.Get("X-Ukar-Workspace")); ws != "" {
			if resolved := strings.TrimSpace(h.wsRoot(r.Context(), ws)); resolved != "" {
				root = resolved
			}
		}
	}
	specAbs, err := resolveExistingFileInRoot(root, req.SpecPath, ".tla")
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, fmt.Sprintf("invalid spec_path: %v", err))
		return
	}
	check := formalspec.CheckRequest{SpecPath: specAbs, Timeout: resolveTimeout(req.TimeoutSeconds)}
	if req.ConfigPath != "" {
		cfgAbs, cfgErr := resolveExistingFileInRoot(root, req.ConfigPath, ".cfg")
		if cfgErr != nil {
			httputil.WriteError(w, http.StatusBadRequest, fmt.Sprintf("invalid config_path: %v", cfgErr))
			return
		}
		check.ConfigPath = cfgAbs
	}

	if h.mc == nil {
		writeEngineError(w, fmt.Errorf("%w: no model checker is configured", formalspec.ErrEngineUnavailable))
		return
	}
	engine, engErr := h.mc.Engine()
	if engErr != nil {
		writeEngineError(w, engErr)
		return
	}

	jobID := fmt.Sprintf("tlc-%d", rand.Int63()) //nolint:gosec
	job := newTLCJob()
	tlcJobs.Store(jobID, job)
	pruneTLCJobs()

	go runTLCJob(job, h.mc, check)

	httputil.WriteJSON(w, http.StatusAccepted, map[string]any{
		"job_id": jobID,
		"status": "running",
		"engine": engine,
	})
}

// handleTLCStatus polls a TLC job by job_id.
func (h *FormalSpecHandlers) handleTLCStatus(w http.ResponseWriter, r *http.Request) {
	var req tlcStatusReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.JobID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "job_id is required")
		return
	}
	val, ok := tlcJobs.Load(req.JobID)
	if !ok {
		httputil.WriteError(w, http.StatusNotFound, "job not found")
		return
	}
	job := val.(*tlcJob)
	status, output, errMsg, valid, durationMs, _ := job.snapshot()
	body := map[string]any{
		"job_id":      req.JobID,
		"status":      status,
		"valid":       valid,
		"output":      output,
		"error":       errMsg,
		"duration_ms": durationMs,
	}
	if class, engine := job.result(); class != "" {
		body["result_class"], body["engine"] = class, engine
	}
	httputil.WriteJSON(w, http.StatusOK, body)
}

// resolveRepoPath validates path (relative to repoRoot, or absolute) against
// traversal outside repoRoot. It resolves symlinks on both sides before the
// prefix-check so a symlinked escape is caught, not just a literal "..".
// Falls back to the Clean'd (unresolved) path when the target doesn't exist
// yet — EvalSymlinks can't resolve a nonexistent file — but the prefix-check
// still runs against that Clean'd path.
func resolveRepoPath(path string) (string, error) {
	return resolveRepoPathInRoot(repoRoot, path)
}

func resolveRepoPathInRoot(root, path string) (string, error) {
	if strings.TrimSpace(root) == "" {
		root = repoRoot
	}
	var abs string
	if filepath.IsAbs(path) {
		abs = filepath.Clean(path)
	} else {
		abs = filepath.Clean(filepath.Join(root, path))
	}

	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("resolve repo root: %w", err)
	}
	realAbs, err := filepath.EvalSymlinks(abs)
	if err != nil {
		realAbs = abs // target may not exist yet; still enforce the prefix-check below.
	}

	rel, err := filepath.Rel(realRoot, realAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes repo root: %s", path)
	}
	return realAbs, nil
}

// resolveExistingFile validates path via resolveRepoPath, then additionally
// requires it to exist, be a regular file (not a directory), and end in
// wantExt — so a caller can't point spec_path/config_path at an arbitrary
// non-TLA file in the repo and have its contents echoed back via SANY error
// output (review-tlc-async-tool finding, Minor).
func resolveExistingFile(path, wantExt string) (string, error) {
	return resolveExistingFileInRoot(repoRoot, path, wantExt)
}

func resolveExistingFileInRoot(root, path, wantExt string) (string, error) {
	if !strings.HasSuffix(path, wantExt) {
		return "", fmt.Errorf("must end in %s: %s", wantExt, path)
	}
	abs, err := resolveRepoPathInRoot(root, path)
	if err != nil {
		return "", err
	}
	info, statErr := os.Stat(abs)
	if statErr != nil {
		return "", fmt.Errorf("not found: %s", path)
	}
	if info.IsDir() {
		return "", fmt.Errorf("is a directory, not a file: %s", path)
	}
	return abs, nil
}

// pruneTLCJobs evicts completed jobs older than tlcJobMaxAge so tlcJobs
// doesn't grow unbounded (TLC output payloads are larger than reindexJob's,
// so this is enforced here even though the sibling reindexJobs map doesn't).
func pruneTLCJobs() {
	cutoff := time.Now().Add(-tlcJobMaxAge)
	tlcJobs.Range(func(k, v any) bool {
		j := v.(*tlcJob)
		status, _, _, _, _, createdAt := j.snapshot()
		if status != "running" && createdAt.Before(cutoff) {
			tlcJobs.Delete(k)
		}
		return true
	})
}
