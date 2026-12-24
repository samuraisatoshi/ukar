package kbhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

// recSessions records what the service asks of the session server.
type recSessions struct {
	mu      sync.Mutex
	created []swarmapp.OpenSessionRequest
	prompts []string
}

func (s *recSessions) Create(_ context.Context, req swarmapp.OpenSessionRequest) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.created = append(s.created, req)
	return "ses_1", nil
}

func (s *recSessions) Prompt(_ context.Context, _, _, text string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prompts = append(s.prompts, text)
	return 1000, nil
}

func (s *recSessions) Await(ctx context.Context, _, _ string, _ int64) (swarmapp.SessionEnd, error) {
	<-ctx.Done()
	return swarmapp.SessionEnd{}, ctx.Err()
}

func (s *recSessions) Abort(context.Context, string, string) error  { return nil }
func (s *recSessions) Delete(context.Context, string, string) error { return nil }
func (s *recSessions) Find(context.Context, string, swarmapp.SessionTag) ([]string, error) {
	return nil, nil
}

type dirProv struct{}

func (dirProv) Provision(_ context.Context, workerID, _ string) (string, error) {
	return "/wt/" + workerID, nil
}
func (dirProv) Release(context.Context, string) error { return nil }

func newStartMux(t *testing.T) (*http.ServeMux, *recSessions) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	proj := swarmapp.NewSwarmProjection()
	em := swarm.NewInMemoryEmitter()
	t.Cleanup(em.Close)
	sess := &recSessions{}
	reg := swarmapp.NewWorkerRegistry(swarmapp.NopRunCompletionNotifier{})
	svc := swarmapp.NewSwarmService(dirProv{}, tapForTest{inner: em, proj: proj}).WithWorkerSessions(ctx, sess, reg, time.Minute)
	mux := http.NewServeMux()
	NewSwarmJSONHandlers(svc, proj, "").Register(mux)
	return mux, sess
}

func postStart(mux *http.ServeMux, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/swarm.start", strings.NewReader(body)))
	return rec
}

func TestSwarmStart_WithPromptAndModel_PassesOptions(t *testing.T) {
	mux, sess := newStartMux(t)
	rec := postStart(mux, `{"workerId":"w1","branch":"feat/a","runId":"r","prompt":"do the card","model":"ukar-no-route/none"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if len(sess.created) != 1 || len(sess.prompts) != 1 || sess.prompts[0] != "do the card" {
		t.Fatalf("created %v prompts %v, want one session with the prompt", sess.created, sess.prompts)
	}
	if c := sess.created[0]; c.ProviderID != "ukar-no-route" || c.ModelID != "none" || c.Directory != "/wt/w1" {
		t.Fatalf("session request = %+v, want provider ukar-no-route, model none, the worktree", c)
	}
}

func TestSwarmStart_WithoutPrompt_OpensNoSession(t *testing.T) {
	mux, sess := newStartMux(t)
	if rec := postStart(mux, `{"workerId":"w1","branch":"feat/a","runId":"r"}`); rec.Code != http.StatusOK {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if len(sess.created) != 0 || len(sess.prompts) != 0 {
		t.Fatalf("a start without prompt called the session server: %v %v", sess.created, sess.prompts)
	}
}

func TestSwarmStart_BadModel_Is400(t *testing.T) {
	for _, body := range []string{
		`{"workerId":"w1","branch":"b","runId":"r","prompt":"p","model":"no-slash"}`,
		`{"workerId":"w1","branch":"b","runId":"r","prompt":"p","model":"/none"}`,
		`{"workerId":"w1","branch":"b","runId":"r","prompt":"p","model":"prov/"}`,
		`{"workerId":"w1","branch":"b","runId":"r","model":"prov/m"}`,
	} {
		mux, sess := newStartMux(t)
		rec := postStart(mux, body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "model") {
			t.Fatalf("%s: %d %s, want 400 that names the model", body, rec.Code, rec.Body.String())
		}
		sess.mu.Lock()
		n := len(sess.created)
		sess.mu.Unlock()
		if n != 0 {
			t.Fatalf("%s: a rejected start created a session", body)
		}
	}
}
