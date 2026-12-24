// CD-OLLAMA-CLOUD-GATEWAY: roteamento -cloud, Bearer, masking e default local.
package ollama

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCredFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "ollama.cloud")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNewClient_NoCredFile_NoCloud(t *testing.T) {
	t.Setenv("UKAR_OLLAMA_CLOUD_FILE", filepath.Join(t.TempDir(), "absent"))
	c := NewClient()
	if c.cloud != nil {
		t.Fatal("sem ollama.cloud o cloud sibling deve ser nil (comportamento atual preservado)")
	}
	got, model, err := c.ForModel("llama3.2")
	if err != nil || got != c || model != "llama3.2" {
		t.Fatalf("modelo sem sufixo deve ficar no local intacto: %v %v %v", got, model, err)
	}
	if _, _, err := c.ForModel("gpt-oss:120b-cloud"); err == nil || !strings.Contains(err.Error(), "ollama.cloud") {
		t.Fatalf("-cloud sem credencial deve falhar com contexto, got: %v", err)
	}
}

func TestNewClient_CredFile_RoutesAndStripsSuffix(t *testing.T) {
	t.Setenv("UKAR_OLLAMA_CLOUD_FILE", writeCredFile(t, "# conta free\nAPI_KEY=sk-test-abc123\n"))
	c := NewClient()
	if c.cloud == nil {
		t.Fatal("com ollama.cloud o cloud sibling deve existir")
	}
	cl, model, err := c.ForModel("gpt-oss:120b-cloud")
	if err != nil || cl != c.cloud || model != "gpt-oss:120b" {
		t.Fatalf("sufixo -cloud deve rotear pro cloud com sufixo removido: %v %v %v", cl, model, err)
	}
	if cl.authKey != "sk-test-abc123" || cl.mu == nil {
		t.Fatal("cloud client deve carregar a chave e o mutex de serialização")
	}
	if lc, m, _ := c.ForModel("granite4.1:3b"); lc != c || m != "granite4.1:3b" {
		t.Fatal("sem sufixo deve continuar no local")
	}
}

func TestCloudClient_BearerHeaderAndMasking(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusUnauthorized)
		// resposta hostil ecoando a credencial — masking obrigatório
		_, _ = w.Write([]byte(`{"error":"bad key sk-test-abc123"}`))
	}))
	defer srv.Close()
	t.Setenv("UKAR_OLLAMA_CLOUD_FILE", writeCredFile(t, "API_KEY=sk-test-abc123"))
	t.Setenv("UKAR_OLLAMA_CLOUD_URL", srv.URL)
	c := NewClient()
	cl, model, err := c.ForModel("x-cloud")
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	perr := cl.postJSON(context.Background(), "/api/generate", map[string]string{"model": model}, &out)
	if gotAuth != "Bearer sk-test-abc123" {
		t.Fatalf("Bearer ausente/errado: %q", gotAuth)
	}
	if perr == nil {
		t.Fatal("esperava erro 401")
	}
	if strings.Contains(perr.Error(), "sk-test-abc123") {
		t.Fatalf("API key vazou no erro: %v", perr)
	}
	if !strings.Contains(perr.Error(), "[MASKED]") {
		t.Fatalf("erro deve conter [MASKED]: %v", perr)
	}
}

func TestLocalClient_NoBearer(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	t.Setenv("UKAR_OLLAMA_CLOUD_FILE", filepath.Join(t.TempDir(), "absent"))
	t.Setenv("OLLAMA_URL", srv.URL)
	c := NewClient()
	var out map[string]any
	if err := c.postJSON(context.Background(), "/api/generate", map[string]string{}, &out); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "" {
		t.Fatalf("client local não pode enviar Authorization, got %q", gotAuth)
	}
}
