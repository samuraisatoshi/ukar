package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

func newDeployContainerServer() *httptest.Server {
	h := httpapi.NewDeployContainerHandlers()
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

func postDeploy(t *testing.T, srv *httptest.Server, path string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(srv.URL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("post %s: %v", path, err)
	}
	return resp
}

func TestEP031SmokeDeployContainer(t *testing.T) {
	srv := newDeployContainerServer()
	defer srv.Close()

	// ── generate: creates 3 files ─────────────────────────────────────────────
	t.Run("generate creates 3 files", func(t *testing.T) {
		outDir := t.TempDir()
		repoRoot := t.TempDir()
		// Write a valid base-images.yaml
		iacDir := filepath.Join(repoRoot, "iac")
		os.MkdirAll(iacDir, 0o755)
		os.WriteFile(filepath.Join(iacDir, "base-images.yaml"), []byte(`
schema_version: "1"
images:
  terraform:
    repository: hashicorp/terraform
    tag: "1.8"
    digest: sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
  gcloud_sdk:
    repository: gcr.io/google.com/cloudsdktool/cloud-sdk
    tag: slim
    variant: slim
    digest: sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
`), 0o644)

		resp := postDeploy(t, srv, "/tools/deploy-container-generate", map[string]any{
			"output_dir": outDir,
			"repo_root":  repoRoot,
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		// Verify 3 files created
		for _, name := range []string{"Dockerfile", "entrypoint.sh", ".dockerignore"} {
			if _, err := os.Stat(filepath.Join(outDir, name)); err != nil {
				t.Errorf("expected file %s to exist: %v", name, err)
			}
		}
	})

	// ── generate: missing output_dir → 400 ───────────────────────────────────
	t.Run("generate missing output_dir returns 400", func(t *testing.T) {
		resp := postDeploy(t, srv, "/tools/deploy-container-generate", map[string]any{})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400, got %d", resp.StatusCode)
		}
	})

	// ── push preview: returns metadata ────────────────────────────────────────
	t.Run("push preview returns metadata", func(t *testing.T) {
		outDir := t.TempDir()
		resp := postDeploy(t, srv, "/tools/deploy-container-push", map[string]any{
			"output_dir": outDir,
			"tag":        "us-central1-docker.pkg.dev/proj/repo/svc:v1.0.0",
			"registry":   "us-central1-docker.pkg.dev/proj/repo",
			"builder_sa": "sa@proj.iam.gserviceaccount.com",
			"preview":    true,
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		if out["tag"] == nil {
			t.Errorf("preview response should contain tag, got: %v", out)
		}
	})

	// ── push: sensitive file → 400 ────────────────────────────────────────────
	t.Run("push with sensitive file returns 400", func(t *testing.T) {
		outDir := t.TempDir()
		os.WriteFile(filepath.Join(outDir, ".env"), []byte("SECRET=123"), 0o644)
		resp := postDeploy(t, srv, "/tools/deploy-container-push", map[string]any{
			"output_dir": outDir,
			"tag":        "us-central1-docker.pkg.dev/proj/repo/svc:v1.0.0",
			"registry":   "us-central1-docker.pkg.dev/proj/repo",
			"builder_sa": "sa@proj.iam.gserviceaccount.com",
		})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400 for sensitive file, got %d", resp.StatusCode)
		}
	})

	// ── run: mutable tag :latest → 400 ───────────────────────────────────────
	t.Run("run rejects mutable tag", func(t *testing.T) {
		resp := postDeploy(t, srv, "/tools/deploy-container-run", map[string]any{
			"job_name":     "my-job",
			"image_digest": "gcr.io/proj/svc:latest",
			"triggered_by": "user@example.com",
		})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400 for mutable tag, got %d", resp.StatusCode)
		}
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		if out["error"] == nil {
			t.Errorf("expected error field in response")
		}
	})

	// ── cloudrun-spec: VPC missing for staging → 400 ─────────────────────────
	t.Run("cloudrun-spec staging without VPC returns 400", func(t *testing.T) {
		outDir := t.TempDir()
		resp := postDeploy(t, srv, "/tools/deploy-cloudrun-spec", map[string]any{
			"output_dir":            outDir,
			"job_name":              "my-job",
			"project_id":            "my-project",
			"region":                "us-central1",
			"image_digest":          "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			"service_account_email": "sa@my-project.iam.gserviceaccount.com",
			"environment":           "staging",
		})
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("expected 400 for missing VPC in staging, got %d", resp.StatusCode)
		}
	})

	// ── cloudrun-spec: dev without VPC → 200 + valid YAML file ───────────────
	t.Run("cloudrun-spec dev generates valid YAML", func(t *testing.T) {
		outDir := t.TempDir()
		resp := postDeploy(t, srv, "/tools/deploy-cloudrun-spec", map[string]any{
			"output_dir":            outDir,
			"job_name":              "my-job",
			"project_id":            "my-project",
			"region":                "us-central1",
			"image_digest":          "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			"service_account_email": "sa@my-project.iam.gserviceaccount.com",
			"environment":           "dev",
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d", resp.StatusCode)
		}
		if _, err := os.Stat(filepath.Join(outDir, "cloudrunjob.yaml")); err != nil {
			t.Errorf("expected cloudrunjob.yaml to exist: %v", err)
		}
	})
}
