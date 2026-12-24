package deployhttp

// CD-DEPLOY-MANIFEST-RETIRE: the route deploy.manifest-retire. The handler runs over the real
// ManifestService and an in-memory repo, with fakes for the archive, the graph and the audit trail.
// Each test reads the state back from the fakes, not from the answer.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

const rtEntityID = "dev:service:core-api"

type rtArchive struct {
	recs []depapp.ArchiveRecord
	err  error
}

func (a *rtArchive) ArchiveManifest(_ context.Context, rec depapp.ArchiveRecord) (string, error) {
	if a.err != nil {
		return "", a.err
	}
	a.recs = append(a.recs, rec)
	return "arc-1", nil
}

type rtGraph struct {
	preview    depapp.EntityPreview
	previewErr error
	removeErr  error
	removals   int
	actor      string
	workload   deploy.WorkloadType // the workload type of the last call
}

func (g *rtGraph) PreviewServiceEntity(_ context.Context, _ string, _ deploy.Env, _ string, workload deploy.WorkloadType) (depapp.EntityPreview, error) {
	g.workload = workload
	return g.preview, g.previewErr
}

func (g *rtGraph) RemoveServiceEntity(_ context.Context, _ string, _ deploy.Env, _ string, workload deploy.WorkloadType, _, actor string) (depapp.EntityRemoval, error) {
	if g.removeErr != nil {
		return depapp.EntityRemoval{}, g.removeErr
	}
	g.actor, g.workload = actor, workload
	g.removals++
	return depapp.EntityRemoval{EntityID: g.preview.EntityID, Removed: true, EntityIDs: g.preview.EntityIDs, EdgeIDs: g.preview.EdgeIDs}, nil
}

type rtRig struct {
	h       *DeployHandlers
	repo    *saRepo
	archive *rtArchive
	graph   *rtGraph
	changes *saLog
	orig    deploy.Manifest
}

func newRtRig(t *testing.T) *rtRig {
	t.Helper()
	orig := saManifest(t, "a@p.iam")
	rig := &rtRig{
		repo:    &saRepo{data: map[string]deploy.Manifest{saKey(orig.Service, orig.Env): orig}},
		archive: &rtArchive{},
		graph:   &rtGraph{preview: depapp.EntityPreview{EntityID: rtEntityID, Exists: true, EdgeIDs: []string{"e1", "e2"}}},
		changes: &saLog{},
		orig:    orig,
	}
	svc := depapp.NewManifestService(depapp.ManifestPorts{Manifests: rig.repo, Archive: rig.archive, Graph: rig.graph, Changes: rig.changes}, saClock{})
	rig.h = NewDeployHandlers(DeployDeps{Manifest: svc, BootWorkspaceID: "WS-BOOT"})
	return rig
}

func rtBody(service, env, reason string, dryRun bool) string {
	return fmt.Sprintf(`{"service":%q,"env":%q,"reason":%q,"dry_run":%v}`, service, env, reason, dryRun)
}

func retireCall(h *DeployHandlers, body string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/tools/deploy.manifest-retire", strings.NewReader(body))
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.handleManifestRetire(w, r)
	return w
}

func (g *rtRig) stored() bool {
	_, err := g.repo.GetManifest(context.Background(), g.orig.Service, g.orig.Env)
	return err == nil
}

// untouched fails the test when a call wrote anything.
func (g *rtRig) untouched(t *testing.T) {
	t.Helper()
	if !g.stored() || len(g.archive.recs) != 0 || g.graph.removals != 0 || len(g.changes.got) != 0 || g.repo.saves != 0 {
		t.Fatalf("the call wrote: stored=%v archive=%d removals=%d audit=%d saves=%d",
			g.stored(), len(g.archive.recs), g.graph.removals, len(g.changes.got), g.repo.saves)
	}
}

func decodeRetire(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("the answer is not JSON: %v (%s)", err, w.Body.String())
	}
	return got
}

func TestRetireRoute_RealCallAnswersWithTheArchiveTheEntityTheEdgesAndTheAudit(t *testing.T) {
	rig := newRtRig(t)
	w := retireCall(rig.h, rtBody("core-api", "dev", "  stale since March  ", false), map[string]string{"X-Ukar-Session-ID": "sess-9"})
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", w.Code, w.Body.String())
	}
	got := decodeRetire(t, w)
	want := map[string]any{
		"dry_run": false, "ok": true, "service": "core-api", "env": "dev", "reason": "stale since March",
		"archive_id": "arc-1", "entity_id": rtEntityID, "entity_removed": true, "audit_recorded": true,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	if !reflect.DeepEqual(got["steps"], []any{"archive", "delete-manifest", "remove-entity", "audit"}) {
		t.Errorf("steps = %v", got["steps"])
	}
	if !reflect.DeepEqual(got["edge_ids"], []any{"e1", "e2"}) {
		t.Errorf("edge_ids = %v", got["edge_ids"])
	}
	if rig.stored() {
		t.Error("the manifest must be gone")
	}
	if len(rig.archive.recs) != 1 || rig.archive.recs[0].Manifest.EnvVars[0].Value != "db-pass:3" {
		t.Fatalf("the archive row must hold the raw reference: %+v", rig.archive.recs)
	}
	if strings.Contains(w.Body.String(), "db-pass:3") {
		t.Errorf("the answer holds a raw secret reference: %s", w.Body.String())
	}
	if len(rig.changes.got) != 1 || rig.changes.got[0].Op != "retire" || rig.changes.got[0].Actor != "sess-9" || rig.changes.got[0].WorkspaceID != "WS-BOOT" {
		t.Errorf("audit entries = %+v", rig.changes.got)
	}
	if rig.graph.actor != "sess-9" {
		t.Errorf("the graph removal got the actor %q, want sess-9", rig.graph.actor)
	}
}

func TestRetireRoute_DryRunWritesNothingAndListsWhatWouldGo(t *testing.T) {
	rig := newRtRig(t)
	w := retireCall(rig.h, rtBody("core-api", "dev", "stale", true), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", w.Code, w.Body.String())
	}
	got := decodeRetire(t, w)
	if got["dry_run"] != true || got["ok"] != true || got["entity_id"] != rtEntityID || got["entity_removed"] != false || got["audit_recorded"] != false {
		t.Errorf("bad dry run answer: %s", w.Body.String())
	}
	if _, has := got["archive_id"]; has {
		t.Errorf("a dry run has no archive id: %s", w.Body.String())
	}
	if !reflect.DeepEqual(got["edge_ids"], []any{"e1", "e2"}) {
		t.Errorf("edge_ids = %v", got["edge_ids"])
	}
	rig.untouched(t)
}

func TestRetireRoute_AServiceWithNoEntityGivesAnEmptyEdgeList(t *testing.T) {
	rig := newRtRig(t)
	rig.graph.preview = depapp.EntityPreview{EntityID: rtEntityID, Exists: false}
	w := retireCall(rig.h, rtBody("core-api", "dev", "stale", false), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"edge_ids":[]`) || !strings.Contains(w.Body.String(), `"entity_removed":false`) {
		t.Errorf("want an empty edge list and entity_removed false: %s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "remove-entity") || rig.graph.removals != 0 {
		t.Errorf("no entity means no removal step: %s", w.Body.String())
	}
	if rig.stored() {
		t.Error("the manifest must be gone")
	}
}

func TestRetireRoute_Refusals(t *testing.T) {
	notReady := fmt.Errorf("%w: entity graph: correction store not configured", depapp.ErrRetireNotConfigured)
	tests := []struct {
		name  string
		body  string
		setup func(g *rtRig)
		want  int
	}{
		{"no service", rtBody("", "dev", "stale", false), nil, http.StatusBadRequest},
		{"no env", rtBody("core-api", " ", "stale", false), nil, http.StatusBadRequest},
		{"not JSON", `{"service":`, nil, http.StatusBadRequest},
		{"no reason", rtBody("core-api", "dev", "", false), nil, http.StatusUnprocessableEntity},
		{"only spaces as the reason", rtBody("core-api", "dev", "   ", false), nil, http.StatusUnprocessableEntity},
		{"a reason over 500 bytes", rtBody("core-api", "dev", strings.Repeat("a", 501), false), nil, http.StatusUnprocessableEntity},
		{"no reason on a dry run", rtBody("core-api", "dev", "", true), nil, http.StatusUnprocessableEntity},
		{"no manifest", rtBody("ghost-api", "dev", "stale", false), nil, http.StatusNotFound},
		{"the graph cannot remove", rtBody("core-api", "dev", "stale", false), func(g *rtRig) { g.graph.previewErr = notReady }, http.StatusServiceUnavailable},
		{"the graph cannot remove, dry run", rtBody("core-api", "dev", "stale", true), func(g *rtRig) { g.graph.previewErr = notReady }, http.StatusServiceUnavailable},
		{"the graph read fails", rtBody("core-api", "dev", "stale", false), func(g *rtRig) { g.graph.previewErr = errors.New("db down") }, http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newRtRig(t)
			if tt.setup != nil {
				tt.setup(rig)
			}
			w := retireCall(rig.h, tt.body, nil)
			if w.Code != tt.want {
				t.Fatalf("want %d, got %d (%s)", tt.want, w.Code, w.Body.String())
			}
			rig.untouched(t)
		})
	}
}

func TestRetireRoute_NoRetirePortsMeansNoRetire(t *testing.T) {
	rig := newRtRig(t)
	svc := depapp.NewManifestService(depapp.ManifestPorts{Manifests: rig.repo}, saClock{})
	h := NewDeployHandlers(DeployDeps{Manifest: svc, BootWorkspaceID: "WS-BOOT"})
	w := retireCall(h, rtBody("core-api", "dev", "stale", false), nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503, got %d (%s)", w.Code, w.Body.String())
	}
	if !rig.stored() {
		t.Fatal("a call that cannot run deleted the manifest")
	}
}

// rtDeleteFails is a repo that cannot delete.
type rtDeleteFails struct{ *saRepo }

func (rtDeleteFails) DeleteManifest(context.Context, string, deploy.Env) error {
	return errors.New("db timeout")
}

// A step that stops the retire answers 409 with the safe text: the step and what is left. The cause
// is never in the answer: WriteError would hide it for a 5xx, and it can hold details of the database.
func TestRetireRoute_AStepThatStopsTheRetireAnswers409AndSaysWhatIsLeft(t *testing.T) {
	t.Run("the archive fails: nothing changed", func(t *testing.T) {
		rig := newRtRig(t)
		rig.archive.err = errors.New("disk full")
		w := retireCall(rig.h, rtBody("core-api", "dev", "stale", false), nil)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "step archive: nothing was changed") {
			t.Fatalf("want 409 that says nothing changed, got %d (%s)", w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "disk full") {
			t.Errorf("the answer holds the cause: %s", w.Body.String())
		}
		rig.untouched(t)
	})
	t.Run("the delete fails: the manifest and the copy stay", func(t *testing.T) {
		rig := newRtRig(t)
		svc := depapp.NewManifestService(depapp.ManifestPorts{Manifests: rtDeleteFails{rig.repo}, Archive: rig.archive, Graph: rig.graph, Changes: rig.changes}, saClock{})
		h := NewDeployHandlers(DeployDeps{Manifest: svc, BootWorkspaceID: "WS-BOOT"})
		w := retireCall(h, rtBody("core-api", "dev", "stale", false), nil)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "step delete-manifest") || !strings.Contains(w.Body.String(), "arc-1") {
			t.Fatalf("want 409 with the step and the archive id, got %d (%s)", w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "db timeout") {
			t.Errorf("the answer holds the cause: %s", w.Body.String())
		}
		if !rig.stored() || len(rig.archive.recs) != 1 || len(rig.changes.got) != 0 || rig.graph.removals != 0 {
			t.Errorf("stored=%v archive=%d audit=%d removals=%d", rig.stored(), len(rig.archive.recs), len(rig.changes.got), rig.graph.removals)
		}
	})
	t.Run("the entity removal fails: the manifest is gone and the copy stays", func(t *testing.T) {
		rig := newRtRig(t)
		rig.graph.removeErr = errors.New("constraint violation")
		w := retireCall(rig.h, rtBody("core-api", "dev", "stale", false), nil)
		if w.Code != http.StatusConflict {
			t.Fatalf("want 409, got %d (%s)", w.Code, w.Body.String())
		}
		for _, want := range []string{rtEntityID, "arc-1", "icg_entity-delete", "step remove-entity"} {
			if !strings.Contains(w.Body.String(), want) {
				t.Errorf("the answer must contain %q: %s", want, w.Body.String())
			}
		}
		if strings.Contains(w.Body.String(), "constraint violation") {
			t.Errorf("the answer holds the cause: %s", w.Body.String())
		}
		if rig.stored() || len(rig.archive.recs) != 1 || len(rig.changes.got) != 0 {
			t.Errorf("stored=%v archive=%d audit=%d", rig.stored(), len(rig.archive.recs), len(rig.changes.got))
		}
	})
}
func TestRetireRoute_AFailedAuditWriteKeepsTheRetireAndSaysSo(t *testing.T) {
	rig := newRtRig(t)
	rig.changes.err = errors.New("audit store down")
	w := retireCall(rig.h, rtBody("core-api", "dev", "stale", false), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", w.Code, w.Body.String())
	}
	if got := decodeRetire(t, w); got["audit_recorded"] != false || got["archive_id"] != "arc-1" || got["entity_removed"] != true {
		t.Errorf("bad answer: %s", w.Body.String())
	}
	if rig.stored() {
		t.Error("the manifest must be gone")
	}
}

// The retire goes through the same ownership check as add-sa: a workspace that is not the owner is
// refused, for a real call and for a dry run.
func TestRetireRoute_ANonOwnerIsRefusedAndTheOwnerIsNot(t *testing.T) {
	build := func() *rtRig {
		rig := newRtRig(t)
		svc := depapp.NewManifestService(depapp.ManifestPorts{Manifests: rig.repo, Archive: rig.archive, Graph: rig.graph, Changes: rig.changes}, saClock{})
		rig.h = NewDeployHandlers(DeployDeps{ManifestFactory: func(string) DeployManifestSvc { return svc }, BootWorkspaceID: "WS-BOOT"})
		return rig
	}
	for _, dry := range []bool{false, true} {
		rig := build()
		w := retireCall(rig.h, rtBody("core-api", "dev", "stale", dry), map[string]string{"X-Ukar-Workspace": "WS-OTHER"})
		if w.Code != http.StatusForbidden {
			t.Fatalf("dry=%v: a non-owner wants 403, got %d (%s)", dry, w.Code, w.Body.String())
		}
		rig.untouched(t)
	}
	rig := build()
	if w := retireCall(rig.h, rtBody("core-api", "dev", "stale", false), map[string]string{"X-Ukar-Workspace": "WS-OWNER"}); w.Code != http.StatusOK {
		t.Fatalf("the owner wants 200, got %d (%s)", w.Code, w.Body.String())
	}
	if rig.stored() {
		t.Error("the owner's retire must delete the manifest")
	}
}

// The audit entry and the graph call belong to the governance scope that stores the manifest.
func TestRetireRoute_TheAuditEntryCarriesTheGovernanceScope(t *testing.T) {
	rig := newRtRig(t)
	svc := depapp.NewManifestService(depapp.ManifestPorts{Manifests: rig.repo, Archive: rig.archive, Graph: rig.graph, Changes: rig.changes}, saClock{})
	h := NewDeployHandlers(DeployDeps{Manifest: svc, BootWorkspaceID: "WS-BOOT", Workspaces: saScoper{scope: "ORCH"}})
	w := retireCall(h, rtBody("core-api", "dev", "stale", false), map[string]string{"X-Ukar-Workspace": "WS-OWNER"})
	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", w.Code, w.Body.String())
	}
	if len(rig.changes.got) != 1 || rig.changes.got[0].WorkspaceID != "ORCH" {
		t.Fatalf("audit entries = %+v, want the scope ORCH", rig.changes.got)
	}
	if len(rig.archive.recs) != 1 || rig.archive.recs[0].WorkspaceID != "ORCH" {
		t.Fatalf("archive rows = %+v, want the scope ORCH", rig.archive.recs)
	}
}

func TestRetireRoute_IsRegistered(t *testing.T) {
	rig := newRtRig(t)
	mux := http.NewServeMux()
	rig.h.Register(mux)
	r := httptest.NewRequest("POST", "/tools/deploy.manifest-retire", strings.NewReader(rtBody("core-api", "dev", "stale", true)))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("the route must be registered and answer 200 for a dry run, got %d (%s)", w.Code, w.Body.String())
	}
}

func TestRetireStatus(t *testing.T) {
	tests := []struct {
		err  error
		want int
	}{
		{fmt.Errorf("x: %w", deploy.ErrRetireReasonRequired), http.StatusUnprocessableEntity},
		{fmt.Errorf("x: %w", depapp.ErrRetireNotConfigured), http.StatusServiceUnavailable},
		{&depapp.RetireError{Step: deploy.RetireStepRemoveEntity, Err: errors.New("x")}, http.StatusConflict},
		{fmt.Errorf("x: %w", deploy.ErrNotFound), http.StatusNotFound},
		{fmt.Errorf("x: %w", errForbidden), http.StatusForbidden},
		{errors.New("disk full"), http.StatusInternalServerError},
	}
	for _, tt := range tests {
		if got := retireStatus(tt.err); got != tt.want {
			t.Errorf("%v: status %d, want %d", tt.err, got, tt.want)
		}
	}
}

// logCapture swaps the default logger for a buffer. The tests of this package do not run in parallel.
func logCapture(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

// The caller gets the safe text, so the cause must reach the operator by the log, at ERROR level.
func TestRetireRoute_AStoppedStepLogsTheCauseAtErrorLevel(t *testing.T) {
	logs := logCapture(t)
	rig := newRtRig(t)
	rig.graph.removeErr = errors.New("constraint violation")
	if w := retireCall(rig.h, rtBody("core-api", "dev", "stale", false), nil); w.Code != http.StatusConflict {
		t.Fatalf("want 409, got %d (%s)", w.Code, w.Body.String())
	}
	out := logs.String()
	for _, want := range []string{"level=ERROR", "manifest retire stopped", "step=remove-entity", "service=core-api", "archive_id=arc-1", "constraint violation"} {
		if !strings.Contains(out, want) {
			t.Errorf("the log must contain %q: %s", want, out)
		}
	}
}

func TestRetireRoute_AFailedAuditWriteIsLoggedAtErrorLevel(t *testing.T) {
	logs := logCapture(t)
	rig := newRtRig(t)
	rig.changes.err = errors.New("audit store down")
	if w := retireCall(rig.h, rtBody("core-api", "dev", "stale", false), nil); w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", w.Code, w.Body.String())
	}
	out := logs.String()
	for _, want := range []string{"level=ERROR", "manifest retire audit failed", "archive_id=arc-1", "audit store down"} {
		if !strings.Contains(out, want) {
			t.Errorf("the log must contain %q: %s", want, out)
		}
	}
}

func TestRetireRoute_ASuccessfulRetireLogsNoError(t *testing.T) {
	logs := logCapture(t)
	rig := newRtRig(t)
	if w := retireCall(rig.h, rtBody("core-api", "dev", "stale", false), nil); w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", w.Code, w.Body.String())
	}
	if strings.Contains(logs.String(), "level=ERROR") {
		t.Errorf("a clean retire logs no error: %s", logs.String())
	}
}

// A 4xx refusal gives the text that the caller needs. A 5xx hides its text (WriteError does that): the log has it.
func TestRetireRoute_ARefusalGivesItsReasonInTheAnswer(t *testing.T) {
	notReady := fmt.Errorf("%w: entity graph: correction store not configured", depapp.ErrRetireNotConfigured)
	tests := []struct {
		name   string
		body   string
		setup  func(g *rtRig)
		want   int
		text   string
		hidden string
	}{
		{"no service", rtBody("", "dev", "stale", false), nil, http.StatusBadRequest, "service and env are required", ""},
		{"no reason", rtBody("core-api", "dev", "", false), nil, http.StatusUnprocessableEntity, "a retire needs a reason of 1 to 500 bytes", ""},
		{"no manifest", rtBody("ghost-api", "dev", "stale", false), nil, http.StatusNotFound, "not found", ""},
		{"the graph cannot remove", rtBody("core-api", "dev", "stale", false), func(g *rtRig) { g.graph.previewErr = notReady }, http.StatusServiceUnavailable, "internal error", "correction store"},
		{"the graph read fails", rtBody("core-api", "dev", "stale", false), func(g *rtRig) { g.graph.previewErr = errors.New("db down") }, http.StatusInternalServerError, "internal error", "db down"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rig := newRtRig(t)
			if tt.setup != nil {
				tt.setup(rig)
			}
			w := retireCall(rig.h, tt.body, nil)
			if w.Code != tt.want || !strings.Contains(w.Body.String(), tt.text) {
				t.Fatalf("want %d with %q, got %d (%s)", tt.want, tt.text, w.Code, w.Body.String())
			}
			if tt.hidden != "" && strings.Contains(w.Body.String(), tt.hidden) {
				t.Errorf("the answer must hide %q: %s", tt.hidden, w.Body.String())
			}
		})
	}
}
