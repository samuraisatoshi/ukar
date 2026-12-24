package agentshttp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	agentshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/agents"
)

// fakeInstancesSupervisor is a minimal AgentProcessSupervisor for exercising
// the HTTP layer only — Spawn/IsAlive are never called by these handlers.
type fakeInstancesSupervisor struct {
	managed      []appregistry.ManagedInstance
	listErr      error
	terminated   []domain.InstanceID
	terminateErr error
}

func (f *fakeInstancesSupervisor) Spawn(context.Context, domain.AgentProfile) (domain.InstanceID, error) {
	return "", nil
}
func (f *fakeInstancesSupervisor) IsAlive(context.Context, domain.InstanceID) (bool, error) {
	return false, nil
}
func (f *fakeInstancesSupervisor) Terminate(_ context.Context, id domain.InstanceID) error {
	if f.terminateErr != nil {
		return f.terminateErr
	}
	f.terminated = append(f.terminated, id)
	return nil
}
func (f *fakeInstancesSupervisor) ListManaged(context.Context) ([]appregistry.ManagedInstance, error) {
	return f.managed, f.listErr
}

func TestAgentInstancesHandlers_List(t *testing.T) {
	sup := &fakeInstancesSupervisor{
		managed: []appregistry.ManagedInstance{
			{InstanceID: "1b19334e-032f-4a69-bc5e-c0826858c682", Name: "deploy-agent", CWD: "/repo", State: "idle", Status: "ok", StartedAt: time.Unix(1000, 0)},
		},
	}
	srv := httptest.NewServer(func() http.Handler {
		mux := http.NewServeMux()
		agentshttp.NewAgentInstancesHandlers(sup).Register(mux)
		return mux
	}())
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/tools/agent.instances-list")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", resp.StatusCode)
	}
	var body struct {
		Count     int `json:"count"`
		Instances []struct {
			InstanceID string `json:"instance_id"`
			Name       string `json:"name"`
		} `json:"instances"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Count != 1 || len(body.Instances) != 1 {
		t.Fatalf("want 1 instance, got %+v", body)
	}
	if body.Instances[0].Name != "deploy-agent" {
		t.Errorf("got name %q, want %q", body.Instances[0].Name, "deploy-agent")
	}
}

func TestAgentInstancesHandlers_Kill(t *testing.T) {
	t.Setenv("UKAR_AGENT_TOKEN", "test-shared-secret")
	sup := &fakeInstancesSupervisor{}
	srv := httptest.NewServer(func() http.Handler {
		mux := http.NewServeMux()
		agentshttp.NewAgentInstancesHandlers(sup).Register(mux)
		return mux
	}())
	defer srv.Close()

	body, _ := json.Marshal(map[string]string{
		"instance_id":        "1b19334e-032f-4a69-bc5e-c0826858c682",
		"registration_token": "test-shared-secret",
	})
	resp, err := http.Post(srv.URL+"/tools/agent.instances-kill", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d, want 200", resp.StatusCode)
	}
	if len(sup.terminated) != 1 || string(sup.terminated[0]) != "1b19334e-032f-4a69-bc5e-c0826858c682" {
		t.Errorf("Terminate not called with expected id, got %v", sup.terminated)
	}
}

func TestAgentInstancesHandlers_Kill_MissingInstanceID(t *testing.T) {
	t.Setenv("UKAR_AGENT_TOKEN", "test-shared-secret")
	sup := &fakeInstancesSupervisor{}
	srv := httptest.NewServer(func() http.Handler {
		mux := http.NewServeMux()
		agentshttp.NewAgentInstancesHandlers(sup).Register(mux)
		return mux
	}())
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/tools/agent.instances-kill", "application/json", bytes.NewReader([]byte(`{"registration_token":"test-shared-secret"}`)))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status: got %d, want 400", resp.StatusCode)
	}
	if len(sup.terminated) != 0 {
		t.Errorf("Terminate should not have been called, got %v", sup.terminated)
	}
}

func TestAgentInstancesHandlers_Kill_WrongToken_Rejected(t *testing.T) {
	t.Setenv("UKAR_AGENT_TOKEN", "test-shared-secret")
	sup := &fakeInstancesSupervisor{}
	srv := httptest.NewServer(func() http.Handler {
		mux := http.NewServeMux()
		agentshttp.NewAgentInstancesHandlers(sup).Register(mux)
		return mux
	}())
	defer srv.Close()

	body, _ := json.Marshal(map[string]string{
		"instance_id":        "1b19334e-032f-4a69-bc5e-c0826858c682",
		"registration_token": "wrong-token",
	})
	resp, err := http.Post(srv.URL+"/tools/agent.instances-kill", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status: got %d, want 401", resp.StatusCode)
	}
	if len(sup.terminated) != 0 {
		t.Errorf("Terminate should not have been called with a wrong token, got %v", sup.terminated)
	}
}

func TestAgentInstancesHandlers_Kill_TokenNotConfigured_FailsClosed(t *testing.T) {
	// Deliberately no t.Setenv("UKAR_AGENT_TOKEN", ...) — simulates a boot
	// where the shared secret was never configured (SEC-019 fail-closed).
	sup := &fakeInstancesSupervisor{}
	srv := httptest.NewServer(func() http.Handler {
		mux := http.NewServeMux()
		agentshttp.NewAgentInstancesHandlers(sup).Register(mux)
		return mux
	}())
	defer srv.Close()

	body, _ := json.Marshal(map[string]string{"instance_id": "1b19334e-032f-4a69-bc5e-c0826858c682"})
	resp, err := http.Post(srv.URL+"/tools/agent.instances-kill", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status: got %d, want 503", resp.StatusCode)
	}
	if len(sup.terminated) != 0 {
		t.Errorf("Terminate should not have been called when auth is unconfigured, got %v", sup.terminated)
	}
}
