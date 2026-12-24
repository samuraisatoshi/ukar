// CD-OLLAMA-CLOUD-VIA-DAEMON: "-cloud" models served by the signed-in local daemon.
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

const viaSetting = "UKAR_OLLAMA_CLOUD_VIA"

// recorder serves a canned /api/generate answer and records what it received.
type recorder struct {
	hits  atomic.Int32
	model atomic.Value
	auth  atomic.Value
	srv   *httptest.Server
}

func (r *recorder) gotModel() string { s, _ := r.model.Load().(string); return s }
func (r *recorder) gotAuth() string  { s, _ := r.auth.Load().(string); return s }

func newRecorder(t *testing.T, status int) *recorder {
	t.Helper()
	r := &recorder{}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.hits.Add(1)
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(req.Body).Decode(&body)
		r.model.Store(body.Model)
		r.auth.Store(req.Header.Get("Authorization"))
		w.WriteHeader(status)
		if status == http.StatusOK {
			_, _ = w.Write([]byte(`{"response":"ok"}`))
			return
		}
		_, _ = w.Write([]byte(`{"error":"Unauthorized"}`))
	}))
	t.Cleanup(r.srv.Close)
	return r
}

// viaSetup wires a fake daemon (OLLAMA_URL) and a fake cloud endpoint, then builds the client.
func viaSetup(t *testing.T, via string, withCredFile bool, daemonStatus int) (daemon, cloud *recorder, c *Client) {
	t.Helper()
	daemon = newRecorder(t, daemonStatus)
	cloud = newRecorder(t, http.StatusOK)
	t.Setenv("OLLAMA_URL", daemon.srv.URL)
	t.Setenv("UKAR_OLLAMA_CLOUD_URL", cloud.srv.URL)
	t.Setenv(viaSetting, via)
	if withCredFile {
		t.Setenv("UKAR_OLLAMA_CLOUD_FILE", writeCredFile(t, "API_KEY=sk-test-abc123"))
	} else {
		t.Setenv("UKAR_OLLAMA_CLOUD_FILE", filepath.Join(t.TempDir(), "absent"))
	}
	return daemon, cloud, NewClient()
}

func complete(c *Client, model string) (string, error) {
	return NewLocalInferenceForModel(c, model).Complete(context.Background(), inference.CompletionRequest{Prompt: "hi"})
}

func TestCloudViaDaemon_SendsNameUnchangedToDaemonWithoutKey(t *testing.T) {
	daemon, cloud, c := viaSetup(t, "daemon", true, http.StatusOK)
	got, err := complete(c, "gpt-oss:120b-cloud")
	if err != nil || got != "ok" {
		t.Fatalf("want ok, got %q, %v", got, err)
	}
	if daemon.hits.Load() != 1 || daemon.gotModel() != "gpt-oss:120b-cloud" {
		t.Fatalf("daemon should get the unchanged name once: hits=%d model=%q", daemon.hits.Load(), daemon.gotModel())
	}
	if daemon.gotAuth() != "" {
		t.Fatalf("the daemon route must send no Authorization header, got %q", daemon.gotAuth())
	}
	if cloud.hits.Load() != 0 {
		t.Fatalf("the cloud endpoint must receive nothing, got %d hits", cloud.hits.Load())
	}
}

func TestCloudViaDaemon_NoCredentialFileNeeded(t *testing.T) {
	daemon, _, c := viaSetup(t, "daemon", false, http.StatusOK)
	if got, err := complete(c, "gpt-oss:20b-cloud"); err != nil || got != "ok" {
		t.Fatalf("want ok without a credential file, got %q, %v", got, err)
	}
	if daemon.hits.Load() != 1 {
		t.Fatalf("daemon hits=%d, want 1", daemon.hits.Load())
	}
}

func TestCloudViaDaemon_ValueIsCaseAndSpaceInsensitive(t *testing.T) {
	_, _, c := viaSetup(t, "  Daemon ", true, http.StatusOK)
	cl, model, err := c.ForModel("gpt-oss:120b-cloud")
	if err != nil || cl != c || model != "gpt-oss:120b-cloud" {
		t.Fatalf("want the local client and the unchanged name, got %v %q %v", cl == c, model, err)
	}
}

func TestCloudViaDaemon_NamesWithoutSuffixStayLocal(t *testing.T) {
	_, _, c := viaSetup(t, "daemon", true, http.StatusOK)
	if cl, model, err := c.ForModel("llama3.2"); err != nil || cl != c || model != "llama3.2" {
		t.Fatalf("got %v %q %v", cl == c, model, err)
	}
}

func TestCloudViaDaemon_DaemonErrorIsReturnedWithoutCloudRetry(t *testing.T) {
	daemon, cloud, c := viaSetup(t, "daemon", true, http.StatusUnauthorized)
	_, err := complete(c, "gpt-oss:120b-cloud")
	if err == nil || !strings.Contains(err.Error(), "status 401") {
		t.Fatalf("want the daemon's 401 returned, got %v", err)
	}
	if daemon.hits.Load() != 1 || cloud.hits.Load() != 0 {
		t.Fatalf("no retry through the cloud key: daemon=%d cloud=%d", daemon.hits.Load(), cloud.hits.Load())
	}
}

func TestCloudViaDirectOrUnset_KeepsTheKeyRoute(t *testing.T) {
	for _, via := range []string{"direct", ""} {
		t.Run("via="+via, func(t *testing.T) {
			daemon, cloud, c := viaSetup(t, via, true, http.StatusOK)
			if got, err := complete(c, "gpt-oss:120b-cloud"); err != nil || got != "ok" {
				t.Fatalf("want ok, got %q, %v", got, err)
			}
			if cloud.hits.Load() != 1 || cloud.gotModel() != "gpt-oss:120b" || cloud.gotAuth() != "Bearer sk-test-abc123" {
				t.Fatalf("cloud should get the stripped name with the key: hits=%d model=%q auth set=%v",
					cloud.hits.Load(), cloud.gotModel(), cloud.gotAuth() != "")
			}
			if daemon.hits.Load() != 0 {
				t.Fatalf("daemon must receive nothing, got %d hits", daemon.hits.Load())
			}
		})
	}
}

func TestCloudViaDirectOrUnset_NoCredentialFileFailsWithContext(t *testing.T) {
	for _, via := range []string{"direct", ""} {
		t.Run("via="+via, func(t *testing.T) {
			_, _, c := viaSetup(t, via, false, http.StatusOK)
			if _, _, err := c.ForModel("gpt-oss:120b-cloud"); err == nil || !strings.Contains(err.Error(), "ollama.cloud") {
				t.Fatalf("want the existing no-credential error, got %v", err)
			}
		})
	}
}

func TestCloudViaUnknownValue_IsLoggedAndIgnored(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	_, _, c := viaSetup(t, "daemom", true, http.StatusOK)
	if !strings.Contains(buf.String(), "unknown "+viaSetting) || !strings.Contains(buf.String(), "value=daemom") {
		t.Fatalf("the unknown value must be logged, got %q", buf.String())
	}
	cl, model, err := c.ForModel("gpt-oss:120b-cloud")
	if err != nil || cl != c.cloud || model != "gpt-oss:120b" {
		t.Fatalf("an unknown value must leave the key route in place: %v %q %v", cl == c.cloud, model, err)
	}
}
