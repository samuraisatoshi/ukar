package opencodeserve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testPassword = "s3cret-test-password"
	testVersion  = "opencode v2.3.0"
	fakeSession  = "ses_fake123"
)

// fakeV2 is a stand-in for `opencode serve` v2.3: JSON on the /api paths, the
// web page (200 text/html) on every other path, as the real server does.
type fakeV2 struct {
	*httptest.Server
	mu           sync.Mutex
	createBody   map[string]any
	runningPolls int      // ActiveSessions lists the session as running this many times
	idleSeq      []*int64 // session time.idle per GET /api/session/{id}; the last value repeats
	outcome      string
	deleted      bool
	messageQuery string
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func notFound(w http.ResponseWriter, id string) {
	writeJSON(w, http.StatusNotFound, `{"_tag":"SessionNotFoundError","sessionID":"`+id+`","message":"Session not found: `+id+`"}`)
}

func newFakeV2(t *testing.T) *fakeV2 {
	t.Helper()
	f := &fakeV2{outcome: "succeeded"}
	mux := http.NewServeMux()
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if u, p, ok := r.BasicAuth(); !ok || u != basicAuthUser || p != testPassword {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<!doctype html><html></html>"))
	})
	mux.HandleFunc("GET /api/session", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"data":[],"cursor":{"previous":null,"next":null}}`)
	}))
	mux.HandleFunc("POST /api/session", auth(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		_ = json.NewDecoder(r.Body).Decode(&f.createBody)
		writeJSON(w, 200, `{"data":{"id":"`+fakeSession+`","projectID":"p"}}`)
	}))
	mux.HandleFunc("POST /api/session/{id}/prompt", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != fakeSession {
			notFound(w, r.PathValue("id"))
			return
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["text"] == "" {
			writeJSON(w, 400, `{"_tag":"InvalidRequestError","kind":"Payload","message":"Missing key at [text]"}`)
			return
		}
		writeJSON(w, 200, `{"data":{"id":"msg_1","sessionID":"`+fakeSession+`","type":"user","time":{"created":1000}}}`)
	}))
	mux.HandleFunc("GET /api/session/active", auth(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.runningPolls > 0 {
			f.runningPolls--
			writeJSON(w, 200, `{"data":{"`+fakeSession+`":{"type":"running"}}}`)
			return
		}
		writeJSON(w, 200, `{"data":{}}`)
	}))
	mux.HandleFunc("GET /api/session/{id}", auth(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.deleted || r.PathValue("id") != fakeSession {
			notFound(w, r.PathValue("id"))
			return
		}
		idle := ""
		if len(f.idleSeq) > 0 {
			if v := f.idleSeq[0]; v != nil {
				idle = `,"idle":` + itoa(*v)
			}
			if len(f.idleSeq) > 1 {
				f.idleSeq = f.idleSeq[1:]
			}
		}
		writeJSON(w, 200, `{"data":{"id":"`+fakeSession+`","outcome":"`+f.outcome+`","time":{"created":900,"updated":1100`+idle+`}}}`)
	}))
	mux.HandleFunc("GET /api/session/{id}/message", auth(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.messageQuery = r.URL.RawQuery
		f.mu.Unlock()
		writeJSON(w, 200, `{"data":[{"type":"idle","outcome":"failed","error":{"type":"provider.no-route","message":"Model unavailable: ollama/x"}}],"cursor":{}}`)
	}))
	mux.HandleFunc("DELETE /api/session/{id}", auth(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.deleted || r.PathValue("id") != fakeSession {
			notFound(w, r.PathValue("id"))
			return
		}
		f.deleted = true
		w.WriteHeader(http.StatusNoContent)
	}))
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

func itoa(v int64) string { b, _ := json.Marshal(v); return string(b) }

func (f *fakeV2) client(t *testing.T, password string) *Client {
	t.Helper()
	c := NewClient(1, password, testVersion)
	c.baseURL = f.URL
	return c
}

func i64(v int64) *int64 { return &v }

func TestClient_Ping_V2Server_OK(t *testing.T) {
	if err := newFakeV2(t).client(t, testPassword).Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
}

func TestClient_Ping_WrongPassword_Unauthorized(t *testing.T) {
	err := newFakeV2(t).client(t, "wrong").Ping(context.Background())
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("want ErrUnauthorized, got %v", err)
	}
}

// A server that answers /api/session with the web page is the v2 failure mode
// of the old client: the error must name the path, the content type and the version.
func TestClient_Ping_PageInsteadOfJSON_NamesPathAndVersion(t *testing.T) {
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<!doctype html>"))
	}))
	defer page.Close()
	c := NewClient(1, testPassword, testVersion)
	c.baseURL = page.URL
	err := c.Ping(context.Background())
	var ce *ContractError
	if !errors.As(err, &ce) {
		t.Fatalf("want ContractError, got %T %v", err, err)
	}
	for _, want := range []string{"GET /api/session", "text/html", testVersion} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

// A server that only speaks the old API (JSON on /session/status, page elsewhere) is not ready.
func TestClient_Ping_OldAPIServer_Fails(t *testing.T) {
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/session/status" {
			writeJSON(w, 200, `{}`)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<!doctype html>"))
	}))
	defer old.Close()
	c := NewClient(1, testPassword, "")
	c.baseURL = old.URL
	err := c.Ping(context.Background())
	var ce *ContractError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "version unknown") {
		t.Fatalf("want ContractError with unknown version, got %v", err)
	}
}

func TestClient_Ping_JSONWithoutData_IsContractError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, `{"other":1}`) }))
	defer srv.Close()
	c := NewClient(1, testPassword, testVersion)
	c.baseURL = srv.URL
	var ce *ContractError
	if err := c.Ping(context.Background()); !errors.As(err, &ce) {
		t.Fatalf("want ContractError, got %v", err)
	}
}

func TestClient_CreateSession_SendsLocationModelAndPermissions(t *testing.T) {
	f := newFakeV2(t)
	id, err := f.client(t, testPassword).CreateSession(context.Background(), CreateSessionRequest{
		Directory: "/work/tree", ProviderID: "ollama", ModelID: "llama3.2:latest",
		Permissions: []Permission{{Action: "read", Resource: "*", Effect: "allow"}},
	})
	if err != nil || id != fakeSession {
		t.Fatalf("CreateSession = %q, %v", id, err)
	}
	got, _ := json.Marshal(f.createBody)
	for _, want := range []string{`"directory":"/work/tree"`, `"providerID":"ollama"`, `"id":"llama3.2:latest"`, `"effect":"allow"`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("create body %s does not contain %s", got, want)
		}
	}
}

func TestClient_CreateSession_NoModelNoPermissions_OmitsThem(t *testing.T) {
	f := newFakeV2(t)
	if _, err := f.client(t, testPassword).CreateSession(context.Background(), CreateSessionRequest{Directory: "/w"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.createBody["model"]; ok {
		t.Error("model must be omitted when not set")
	}
	if _, ok := f.createBody["permissions"]; ok {
		t.Error("permissions must be omitted when not set")
	}
}

func TestClient_CreateSession_RejectsBadInput(t *testing.T) {
	c := newFakeV2(t).client(t, testPassword)
	if _, err := c.CreateSession(context.Background(), CreateSessionRequest{}); err == nil {
		t.Error("empty directory must be rejected")
	}
	if _, err := c.CreateSession(context.Background(), CreateSessionRequest{Directory: "/w", ModelID: "m"}); err == nil {
		t.Error("model id without provider id must be rejected")
	}
}

func TestClient_SendPrompt_ReturnsReceipt(t *testing.T) {
	r, err := newFakeV2(t).client(t, testPassword).SendPrompt(context.Background(), fakeSession, "hello")
	if err != nil || r.MessageID != "msg_1" || r.CreatedMs != 1000 {
		t.Fatalf("SendPrompt = %+v, %v", r, err)
	}
}

func TestClient_SendPrompt_UnknownSession_IsAPIError(t *testing.T) {
	_, err := newFakeV2(t).client(t, testPassword).SendPrompt(context.Background(), "ses_nope", "hello")
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 404 || ae.Tag != "SessionNotFoundError" {
		t.Fatalf("want 404 SessionNotFoundError, got %v", err)
	}
}

func TestClient_SendPrompt_RejectsEmptySessionID(t *testing.T) {
	if _, err := newFakeV2(t).client(t, testPassword).SendPrompt(context.Background(), "", "x"); err == nil {
		t.Fatal("empty sessionID must be rejected")
	}
}

func TestClient_ActiveSessions_ListsRunning(t *testing.T) {
	f := newFakeV2(t)
	f.runningPolls = 1
	c := f.client(t, testPassword)
	got, err := c.ActiveSessions(context.Background())
	if err != nil || got[fakeSession] != "running" {
		t.Fatalf("first poll = %v, %v", got, err)
	}
	got, err = c.ActiveSessions(context.Background())
	if err != nil || len(got) != 0 {
		t.Fatalf("second poll = %v, %v", got, err)
	}
}

func TestClient_Session_ReadsOutcomeAndIdle(t *testing.T) {
	f := newFakeV2(t)
	f.idleSeq = []*int64{i64(2000)}
	info, err := f.client(t, testPassword).Session(context.Background(), fakeSession)
	if err != nil || info.Outcome != "succeeded" || info.IdleMs == nil || *info.IdleMs != 2000 {
		t.Fatalf("Session = %+v, %v", info, err)
	}
}

func TestClient_AwaitFinished_Succeeded_AfterRunningPolls(t *testing.T) {
	f := newFakeV2(t)
	f.runningPolls = 2
	f.idleSeq = []*int64{i64(2000)}
	res, err := f.client(t, testPassword).AwaitFinished(context.Background(), fakeSession, 1000, time.Millisecond)
	if err != nil || res.Outcome != "succeeded" {
		t.Fatalf("AwaitFinished = %+v, %v", res, err)
	}
}

// Race before the loop starts: the session is absent from the active list but its
// idle time is from an earlier run, so the run of this prompt is not finished yet.
func TestClient_AwaitFinished_StaleIdleIsNotFinished(t *testing.T) {
	f := newFakeV2(t)
	f.idleSeq = []*int64{nil, i64(500), i64(999), i64(2000)}

	res, err := f.client(t, testPassword).AwaitFinished(context.Background(), fakeSession, 1000, time.Millisecond)
	if err != nil || res.Outcome != "succeeded" {
		t.Fatalf("AwaitFinished = %+v, %v", res, err)
	}
	if f.idleSeq[0] == nil || *f.idleSeq[0] != 2000 {
		t.Errorf("stale idle values were not all consumed: %v", f.idleSeq)
	}

}

func TestClient_AwaitFinished_Failed_ReturnsRecordedError(t *testing.T) {
	f := newFakeV2(t)
	f.outcome = "failed"
	f.idleSeq = []*int64{i64(1100)}
	res, err := f.client(t, testPassword).AwaitFinished(context.Background(), fakeSession, 1000, time.Millisecond)
	if err != nil || res.Outcome != "failed" || res.ErrType != "provider.no-route" || !strings.Contains(res.ErrMessage, "Model unavailable") {
		t.Fatalf("AwaitFinished = %+v, %v", res, err)
	}
	q, _ := url.ParseQuery(f.messageQuery)
	if q.Get("order") != "desc" || q.Get("limit") != "1" {
		t.Errorf("message query = %q, want order=desc and limit=1", f.messageQuery)
	}
}

func TestClient_AwaitFinished_ContextExpires_ReturnsError(t *testing.T) {
	f := newFakeV2(t)
	f.runningPolls = 1 << 30
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := f.client(t, testPassword).AwaitFinished(ctx, fakeSession, 1000, 5*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want DeadlineExceeded, got %v", err)
	}
}

func TestClient_DeleteSession_204_ThenAlreadyDeleted_IsSuccess(t *testing.T) {
	c := newFakeV2(t).client(t, testPassword)
	for i := 0; i < 2; i++ {
		if err := c.DeleteSession(context.Background(), fakeSession); err != nil {
			t.Fatalf("delete #%d: %v", i+1, err)
		}
	}
}

func TestClient_DeleteSession_UnknownSession_IsSuccess(t *testing.T) {
	if err := newFakeV2(t).client(t, testPassword).DeleteSession(context.Background(), "ses_unknown"); err != nil {
		t.Fatalf("unknown session must count as deleted: %v", err)
	}
}

func TestClient_DeleteSession_RejectsEmptySessionID(t *testing.T) {
	if err := newFakeV2(t).client(t, testPassword).DeleteSession(context.Background(), ""); err == nil {
		t.Fatal("empty sessionID must be rejected")
	}
}

// An id shaped like a path must stay one escaped segment and never reach another endpoint.
func TestClient_DeleteSession_TraversalShapedID_StaysOneEscapedSegment(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c := NewClient(1, testPassword, testVersion)
	c.baseURL = srv.URL
	if err := c.DeleteSession(context.Background(), "../session"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/session/..%2Fsession" {
		t.Fatalf("path sent = %q, want /api/session/..%%2Fsession", gotPath)
	}
}
