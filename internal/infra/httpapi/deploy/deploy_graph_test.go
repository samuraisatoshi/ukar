package deployhttp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

type stubGraphRepo struct {
	graph    deploy.DeployEntityGraph
	loadErr  error
	problems []deploy.ValidationError
}

func (s *stubGraphRepo) Load(_ string) (deploy.DeployEntityGraph, error) {
	return s.graph, s.loadErr
}

func (s *stubGraphRepo) Validate(_ deploy.DeployEntityGraph) []deploy.ValidationError {
	return s.problems
}

func TestDeployGraphValidate_MissingDir(t *testing.T) {
	h := NewDeployHandlers(DeployDeps{Graph: &stubGraphRepo{}})
	req := httptest.NewRequest(http.MethodPost, "/tools/deploy.graph-validate",
		bytes.NewBufferString(`{"workspace_dir":""}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.handleGraphValidate(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestDeployGraphValidate_Clean(t *testing.T) {
	stub := &stubGraphRepo{graph: deploy.NewDeployEntityGraph()}
	h := NewDeployHandlers(DeployDeps{Graph: stub})
	req := httptest.NewRequest(http.MethodPost, "/tools/deploy.graph-validate",
		bytes.NewBufferString(`{"workspace_dir":"/some/path"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.handleGraphValidate(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp graphValidateOKResp
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if !resp.OK {
		t.Fatal("expected ok=true")
	}
}
