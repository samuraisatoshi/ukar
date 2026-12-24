package opencodeserve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
)

// standInSession is one session of standInV2.
type standInSession struct {
	title, outcome    string
	runPolls          int // the active list shows the session running this many times
	idle              int64
	errType, errMsg   string
	prompted, deleted bool
}

// standInV2 is a stateful stand-in of opencode serve v2.3.0 with many sessions.
// The measured shapes are in obsidian-vault/14-Domain-Design/opencode-v2-http-contract.md.
type standInV2 struct {
	*httptest.Server
	mu         sync.Mutex
	seq        int
	sess       map[string]*standInSession
	dropCreate bool   // create the session, then drop the connection (lost answer)
	nextEnd    string // outcome of the next prompted run
	nextPolls  int
	failActive int // the active list answers 503 this many times
}

func newStandInV2(t *testing.T) *standInV2 {
	t.Helper()
	s := &standInV2{sess: make(map[string]*standInSession), nextEnd: "succeeded"}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/session", s.create)
	mux.HandleFunc("GET /api/session", s.list)
	mux.HandleFunc("POST /api/session/{id}/prompt", s.prompt)
	mux.HandleFunc("GET /api/session/active", s.active)
	mux.HandleFunc("GET /api/session/{id}", s.get)
	mux.HandleFunc("GET /api/session/{id}/message", s.messages)
	mux.HandleFunc("POST /api/session/{id}/interrupt", s.interrupt)
	mux.HandleFunc("DELETE /api/session/{id}", s.remove)
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func (s *standInV2) lookup(w http.ResponseWriter, r *http.Request) *standInSession {
	ss := s.sess[r.PathValue("id")]
	if ss == nil || ss.deleted {
		notFound(w, r.PathValue("id"))
		return nil
	}
	return ss
}

func (s *standInV2) create(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title    string `json:"title"`
		Location struct {
			Directory string `json:"directory"`
		} `json:"location"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	s.mu.Lock()
	s.seq++
	id := fmt.Sprintf("ses_%d", s.seq)
	s.sess[id] = &standInSession{title: body.Title}
	drop := s.dropCreate
	s.mu.Unlock()
	if drop {
		conn, _, _ := w.(http.Hijacker).Hijack()
		_ = conn.Close()
		return
	}
	writeJSON(w, 200, `{"data":{"id":"`+id+`"}}`)
}

func (s *standInV2) list(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	search := r.URL.Query().Get("search")
	var items []string
	for id, ss := range s.sess {
		if !ss.deleted && strings.Contains(ss.title, search) {
			items = append(items, `{"id":"`+id+`","title":"`+ss.title+`","location":{"directory":"/wt"}}`)
		}
	}
	writeJSON(w, 200, `{"data":[`+strings.Join(items, ",")+`],"cursor":{}}`)
}

func (s *standInV2) prompt(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ss := s.lookup(w, r)
	if ss == nil {
		return
	}
	ss.prompted, ss.runPolls, ss.outcome = true, s.nextPolls, s.nextEnd
	if ss.outcome == "failed" {
		ss.errType, ss.errMsg = "provider.no-route", "Model unavailable: p/m"
	}
	writeJSON(w, 200, `{"data":{"id":"msg_1","type":"user","time":{"created":1000}}}`)
}

// running reports, and counts down, whether a prompted session still runs.
func (ss *standInSession) running() bool {
	if !ss.prompted || ss.idle != 0 {
		return false
	}
	if ss.runPolls > 0 {
		ss.runPolls--
		return true
	}
	ss.idle = 2000
	return false
}

func (s *standInV2) active(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failActive > 0 {
		s.failActive--
		writeJSON(w, http.StatusServiceUnavailable, `{"_tag":"ServiceUnavailable","message":"busy"}`)
		return
	}
	var items []string
	for id, ss := range s.sess {
		if !ss.deleted && ss.running() {
			items = append(items, `"`+id+`":{"type":"running"}`)
		}
	}
	writeJSON(w, 200, `{"data":{`+strings.Join(items, ",")+`}}`)
}

func (s *standInV2) get(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ss := s.lookup(w, r)
	if ss == nil {
		return
	}
	idle := ""
	if ss.idle != 0 {
		idle = `,"idle":` + itoa(ss.idle)
	}
	writeJSON(w, 200, `{"data":{"id":"`+r.PathValue("id")+`","outcome":"`+ss.outcome+`","time":{"created":900`+idle+`}}}`)
}

func (s *standInV2) messages(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ss := s.lookup(w, r)
	if ss == nil {
		return
	}
	writeJSON(w, 200, `{"data":[{"type":"idle","outcome":"`+ss.outcome+`","error":{"type":"`+ss.errType+`","message":"`+ss.errMsg+`"}}]}`)
}

// interrupt answers as v2.3.0 does: no data envelope.
func (s *standInV2) interrupt(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ss := s.lookup(w, r)
	if ss == nil {
		return
	}
	if ss.prompted && ss.idle == 0 {
		ss.idle, ss.outcome, ss.runPolls = 2000, "interrupted", 0
		writeJSON(w, 200, `{"interrupted":true}`)
		return
	}
	writeJSON(w, 200, `{"interrupted":false}`)
}

func (s *standInV2) remove(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ss := s.lookup(w, r); ss != nil {
		ss.deleted = true
		w.WriteHeader(http.StatusNoContent)
	}
}

// fixedClients gives the same stand-in client for every run, or an error.
type fixedClients struct {
	c   *Client
	err error
}

func (f fixedClients) Client(string) (*Client, error) { return f.c, f.err }

func newAdapter(t *testing.T, s *standInV2) *WorkerSessions {
	t.Helper()
	c := NewClient(1, testPassword, testVersion)
	c.baseURL = s.URL
	return NewWorkerSessions(fixedClients{c: c}, time.Millisecond)
}

var tagW1 = swarmapp.SessionTag{RunID: "r", WorkerID: "w1"}

func openW1(t *testing.T, a *WorkerSessions) (string, int64) {
	t.Helper()
	ctx := context.Background()
	id, err := a.Create(ctx, swarmapp.OpenSessionRequest{Tag: tagW1, Directory: "/wt/w1"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	ms, err := a.Prompt(ctx, "r", id, "do it")
	if err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	return id, ms
}

func TestWorkerSessions_EndOutcomes(t *testing.T) {
	for _, outcome := range []string{"succeeded", "failed"} {
		t.Run(outcome, func(t *testing.T) {
			s := newStandInV2(t)
			s.nextEnd, s.nextPolls = outcome, 3
			a := newAdapter(t, s)
			id, ms := openW1(t, a)
			end, err := a.Await(context.Background(), "r", id, ms)
			if err != nil || end.Outcome != outcome {
				t.Fatalf("Await = %+v, %v; want %s", end, err, outcome)
			}
			if outcome == "failed" && (end.ErrType != "provider.no-route" || end.ErrMessage == "") {
				t.Fatalf("failed end has no error type and message: %+v", end)
			}
		})
	}
}

func TestWorkerSessions_AbortRunning_EndsInterrupted_ThenDelete(t *testing.T) {
	s := newStandInV2(t)
	s.nextPolls = 1 << 30
	a := newAdapter(t, s)
	id, ms := openW1(t, a)
	ctx := context.Background()
	if err := a.Abort(ctx, "r", id); err != nil {
		t.Fatalf("Abort: %v", err)
	}
	if err := a.Abort(ctx, "r", id); err != nil {
		t.Fatalf("Abort of an idle session must be a no-op: %v", err)
	}
	end, err := a.Await(ctx, "r", id, ms)
	if err != nil || end.Outcome != "interrupted" {
		t.Fatalf("Await after abort = %+v, %v; want interrupted", end, err)
	}
	for i := 0; i < 2; i++ {
		if err := a.Delete(ctx, "r", id); err != nil {
			t.Fatalf("Delete #%d: %v", i+1, err)
		}
	}
	if err := a.Abort(ctx, "r", id); err != nil {
		t.Fatalf("Abort of a deleted session must be a no-op: %v", err)
	}
}

func TestWorkerSessions_Find_ExactTagOnly(t *testing.T) {
	s := newStandInV2(t)
	a := newAdapter(t, s)
	ctx := context.Background()
	w1, _ := a.Create(ctx, swarmapp.OpenSessionRequest{Tag: tagW1, Directory: "/wt"})
	_, _ = a.Create(ctx, swarmapp.OpenSessionRequest{Tag: swarmapp.SessionTag{RunID: "r", WorkerID: "w10"}, Directory: "/wt"})
	ids, err := a.Find(ctx, "r", tagW1)
	if err != nil || len(ids) != 1 || ids[0] != w1 {
		t.Fatalf("Find = %v, %v; want only %s (ukar:r:w10 must not match)", ids, err, w1)
	}
}

func TestWorkerSessions_CreateAnswerDropped_IsLost_AndFindRecoversIt(t *testing.T) {
	s := newStandInV2(t)
	s.dropCreate = true
	a := newAdapter(t, s)
	ctx := context.Background()
	_, err := a.Create(ctx, swarmapp.OpenSessionRequest{Tag: tagW1, Directory: "/wt"})
	if !errors.Is(err, swarmapp.ErrSessionAnswerLost) {
		t.Fatalf("Create with a dropped answer = %v, want ErrSessionAnswerLost", err)
	}
	ids, err := a.Find(ctx, "r", tagW1)
	if err != nil || len(ids) != 1 {
		t.Fatalf("Find after the lost answer = %v, %v; want the created session", ids, err)
	}
}

func TestWorkerSessions_PromptRejected_IsNotLost(t *testing.T) {
	a := newAdapter(t, newStandInV2(t))
	_, err := a.Prompt(context.Background(), "r", "ses_unknown", "x")
	var apiErr *APIError
	if err == nil || errors.Is(err, swarmapp.ErrSessionAnswerLost) || !errors.As(err, &apiErr) {
		t.Fatalf("Prompt to an unknown session = %v, want a rejection (APIError), not a lost answer", err)
	}
}

func TestWorkerSessions_NoRunServer_IsRejectionNotLost(t *testing.T) {
	a := NewWorkerSessions(fixedClients{err: ErrNoRunServer}, time.Millisecond)
	_, err := a.Create(context.Background(), swarmapp.OpenSessionRequest{Tag: tagW1, Directory: "/wt"})
	if !errors.Is(err, ErrNoRunServer) || errors.Is(err, swarmapp.ErrSessionAnswerLost) {
		t.Fatalf("Create without a run server = %v, want ErrNoRunServer only", err)
	}
}

func TestClient_InterruptSession_MissingField_IsContractError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, `{"data":{}}`) }))
	defer srv.Close()
	c := NewClient(1, testPassword, testVersion)
	c.baseURL = srv.URL
	_, err := c.InterruptSession(context.Background(), "ses_1")
	var ce *ContractError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "/interrupt") {
		t.Fatalf("InterruptSession = %v, want a ContractError that names the path", err)
	}
}

func TestSupervisor_Client_NoReadyServer(t *testing.T) {
	sup := NewSupervisor("opencode", t.TempDir())
	if _, err := sup.Client("none"); !errors.Is(err, ErrNoRunServer) {
		t.Fatalf("Client of an unknown run = %v, want ErrNoRunServer", err)
	}
}
