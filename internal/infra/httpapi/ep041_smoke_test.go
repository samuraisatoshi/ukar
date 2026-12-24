//go:build smoke

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/workspacehealth"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
	whinfra "github.com/samuraisatoshi/ukar/internal/infra/workspacehealth"
)

// ── stub WorkspaceHealthSvc ───────────────────────────────────────────────────

type stubWHSvc struct {
	nodes     map[string]workspacehealth.WorkspaceNode
	edges     []workspacehealth.DependencyEdge
	cbState   workspacehealth.CBState
	lastDegAt *time.Time
}

func newStubWHSvc() *stubWHSvc {
	return &stubWHSvc{
		nodes: map[string]workspacehealth.WorkspaceNode{
			"ws-a": {ID: "ws-a", Name: "Alpha", Status: workspacehealth.StatusHealthy},
			"ws-b": {ID: "ws-b", Name: "Beta", Status: workspacehealth.StatusDegraded},
		},
		edges:   []workspacehealth.DependencyEdge{{FromID: "ws-a", ToID: "ws-b"}},
		cbState: workspacehealth.CBClosed,
	}
}

func (s *stubWHSvc) GetDeployHealth(_ context.Context, wsID string) (wshttp.DeployHealthResult, error) {
	n, ok := s.nodes[wsID]
	if !ok {
		return wshttp.DeployHealthResult{}, workspacehealth.ErrWorkspaceNotFound
	}
	return wshttp.DeployHealthResult{WorkspaceID: n.ID, OverallStatus: n.Status, DepGraph: s.edges}, nil
}

func (s *stubWHSvc) GetHealthSpecs(_ context.Context, wsID string) (wshttp.HealthSpecsResult, error) {
	if _, ok := s.nodes[wsID]; !ok {
		return wshttp.HealthSpecsResult{}, workspacehealth.ErrWorkspaceNotFound
	}
	var paths []string
	if s.cbState == workspacehealth.CBOpen {
		paths = []string{wsID}
	}
	return wshttp.HealthSpecsResult{
		WorkspaceID:       wsID,
		CircuitState:      s.cbState,
		Failures:          0,
		Threshold:         3,
		DegradedPaths:     paths,
		LastDegradationAt: s.lastDegAt,
	}, nil
}

func (s *stubWHSvc) GetDependencies(_ context.Context, wsID string) ([]wshttp.WorkspaceRef, error) {
	if _, ok := s.nodes[wsID]; !ok {
		return nil, workspacehealth.ErrWorkspaceNotFound
	}
	var refs []wshttp.WorkspaceRef
	for _, e := range s.edges {
		if e.FromID == wsID {
			if n, ok := s.nodes[e.ToID]; ok {
				refs = append(refs, wshttp.WorkspaceRef{ID: n.ID, Name: n.Name, Status: n.Status})
			}
		}
	}
	if refs == nil {
		refs = []wshttp.WorkspaceRef{}
	}
	return refs, nil
}

func (s *stubWHSvc) GetDependents(_ context.Context, wsID string) ([]wshttp.WorkspaceRef, error) {
	if _, ok := s.nodes[wsID]; !ok {
		return nil, workspacehealth.ErrWorkspaceNotFound
	}
	var refs []wshttp.WorkspaceRef
	for _, e := range s.edges {
		if e.ToID == wsID {
			if n, ok := s.nodes[e.FromID]; ok {
				refs = append(refs, wshttp.WorkspaceRef{ID: n.ID, Name: n.Name, Status: n.Status})
			}
		}
	}
	if refs == nil {
		refs = []wshttp.WorkspaceRef{}
	}
	return refs, nil
}

// ── server helpers ────────────────────────────────────────────────────────────

func newWHSmokeSrv(t *testing.T, svc wshttp.WorkspaceHealthSvc) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	wshttp.NewWorkspaceHealthHandlers(svc).Register(mux)
	return httptest.NewServer(mux)
}

func whPost(t *testing.T, srv *httptest.Server, path string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(srv.URL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	return resp
}

func whDecode(t *testing.T, resp *http.Response, dst any) {
	t.Helper()
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		t.Fatalf("decode: %v", err)
	}
}

// ── TestWorkspaceHealth041 ────────────────────────────────────────────────────

func TestWorkspaceHealth041(t *testing.T) {
	stub := newStubWHSvc()
	srv := newWHSmokeSrv(t, stub)
	defer srv.Close()

	t.Run("F1_DeployHealth_Returns_Status", func(t *testing.T) {
		resp := whPost(t, srv, "/tools/workspace-deploy-health", map[string]string{"workspace_id": "ws-a"})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var body map[string]any
		whDecode(t, resp, &body)
		if _, ok := body["overall_status"]; !ok {
			t.Fatal("response missing overall_status field")
		}
	})

	t.Run("F2_IDependOn_Returns_Array", func(t *testing.T) {
		resp := whPost(t, srv, "/tools/workspaces-i-depend-on", map[string]string{"workspace_id": "ws-a"})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var body map[string]any
		whDecode(t, resp, &body)
		deps, ok := body["dependencies"]
		if !ok {
			t.Fatal("response missing dependencies field")
		}
		if _, isList := deps.([]any); !isList {
			t.Fatalf("dependencies must be array, got %T", deps)
		}
	})

	t.Run("F3_HealthSpecs_No5xx", func(t *testing.T) {
		resp := whPost(t, srv, "/tools/health-specs", map[string]string{"workspace_id": "ws-a"})
		if resp.StatusCode >= 500 {
			t.Fatalf("unexpected 5xx: %d", resp.StatusCode)
		}
		var body map[string]any
		whDecode(t, resp, &body)
		if _, ok := body["circuit_state"]; !ok {
			t.Fatal("response missing circuit_state field")
		}
	})

	t.Run("SEC-H01_SSRF_RFC1918_Blocked", func(t *testing.T) {
		transport := whinfra.NewSSRFSafeTransport(nil, &h041MockResolver{addrs: []string{"10.0.0.1"}})
		req, _ := http.NewRequest(http.MethodGet, "http://internal/", nil)
		_, err := transport.RoundTrip(req)
		if err == nil || !whinfra.IsBlockedErr(err) {
			t.Fatalf("expected SSRF block for RFC-1918, got %v", err)
		}
	})

	t.Run("SEC-H05_DNS_Rebind_Detected", func(t *testing.T) {
		err := whinfra.CheckDNSRebind([]string{"1.2.3.4"}, "10.0.0.1")
		if !errors.Is(err, workspacehealth.ErrSSRFDNSRebind) {
			t.Fatalf("expected ErrSSRFDNSRebind, got %v", err)
		}
	})

	t.Run("SEC-H07_CrossWorkspace_Isolation", func(t *testing.T) {
		// ws-a requests its own deps — must not include ws-b's upstream deps
		resp := whPost(t, srv, "/tools/workspaces-i-depend-on", map[string]string{"workspace_id": "ws-b"})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var body struct {
			Dependencies []wshttp.WorkspaceRef `json:"dependencies"`
		}
		whDecode(t, resp, &body)
		for _, d := range body.Dependencies {
			if d.ID == "ws-a" {
				t.Fatal("ws-b must not see ws-a as dependency (no upstream edge)")
			}
		}
	})

	t.Run("SEC-H08_InvalidWorkspace_404", func(t *testing.T) {
		resp := whPost(t, srv, "/tools/workspace-deploy-health", map[string]string{"workspace_id": "nonexistent-ws"})
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 for unknown workspace, got %d", resp.StatusCode)
		}
	})

	t.Run("SEC-H09_CycleDetection", func(t *testing.T) {
		g := workspacehealth.NewDependencyGraph()
		g.AddEdge("ws-x", "ws-y") //nolint:errcheck
		err := g.AddEdge("ws-y", "ws-x")
		if !errors.Is(err, workspacehealth.ErrCyclicDependency) {
			t.Fatalf("expected ErrCyclicDependency, got %v", err)
		}
	})

	t.Run("SEC-H12_CircuitOpen_DegradedPaths", func(t *testing.T) {
		openStub := newStubWHSvc()
		openStub.cbState = workspacehealth.CBOpen
		openSrv := newWHSmokeSrv(t, openStub)
		defer openSrv.Close()

		resp := whPost(t, openSrv, "/tools/health-specs", map[string]string{"workspace_id": "ws-a"})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var body struct {
			DegradedPaths []string `json:"degraded_paths"`
		}
		whDecode(t, resp, &body)
		if len(body.DegradedPaths) == 0 {
			t.Fatal("expected degraded_paths populated when circuit is OPEN")
		}
	})
}

// h041MockResolver is a test-local DNS resolver for SEC-H01.
type h041MockResolver struct{ addrs []string }

func (r *h041MockResolver) LookupHost(_ context.Context, _ string) ([]string, error) {
	return r.addrs, nil
}
