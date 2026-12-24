package kbhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/app/envregistry"
	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
)

// fakeReapKiller records calls instead of touching real OS processes.
type fakeReapKiller struct {
	tmuxKilled []string
	pidsKilled []int
}

func (f *fakeReapKiller) KillTmuxSession(_ context.Context, session string) error {
	f.tmuxKilled = append(f.tmuxKilled, session)
	return nil
}

func (f *fakeReapKiller) KillPID(_ context.Context, pid int) error {
	f.pidsKilled = append(f.pidsKilled, pid)
	return nil
}

func TestHandleTeammateRegister_RejectsMissingFields(t *testing.T) {
	reg := envregistry.New(nil)
	h := NewSwarmTeammateHandlers(reg, swarmapp.NewTeammateReapService(reg, &fakeReapKiller{}), "WS1")
	mux := http.NewServeMux()
	h.Register(mux)

	for _, body := range []string{
		`{"pids":[111]}`,         // missing tmux_session
		`{"tmux_session":"abc"}`, // missing pids
		`{"tmux_session":"abc","pids":[]}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/tools/swarm.teammate-register", strings.NewReader(body))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body=%s: status = %d, want 400: %s", body, rec.Code, rec.Body.String())
		}
	}
}

func TestHandleTeammateRegister_HappyPathIsRetrievableByReap(t *testing.T) {
	withAgentToken(t, "correct-token")
	reg := envregistry.New(nil)
	killer := &fakeReapKiller{}
	h := NewSwarmTeammateHandlers(reg, swarmapp.NewTeammateReapService(reg, killer), "WS1")
	mux := http.NewServeMux()
	h.Register(mux)

	body := strings.NewReader(`{"tmux_session":"claude-swarm-abc","pids":[111,222],"owner":"session-1","card_id":"CD-1","run_id":"run-1","purpose":"web fleet"}`)
	req := httptest.NewRequest(http.MethodPost, "/tools/swarm.teammate-register", body)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("register status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	rows := reg.List(envregistry.Filter{Kind: envregistry.KindSwarmTeammate})
	if len(rows) != 1 {
		t.Fatalf("expected 1 registered row, got %d", len(rows))
	}
	rec2 := rows[0]
	if rec2.EnvID != "claude-swarm-abc" || rec2.Path != "111,222" || rec2.OwnerKind != "swarm" ||
		rec2.CardID != "CD-1" || rec2.TaskID != "run-1" {
		t.Errorf("unexpected registered row: %+v", rec2)
	}

	// swarm.reap-teammates must then be able to find and kill exactly this row.
	reapBody := strings.NewReader(`{"registration_token":"correct-token"}`)
	reapReq := httptest.NewRequest(http.MethodPost, "/tools/swarm.reap-teammates", reapBody)
	reapRec := httptest.NewRecorder()
	mux.ServeHTTP(reapRec, reapReq)
	if reapRec.Code != http.StatusOK {
		t.Fatalf("reap status = %d, want 200: %s", reapRec.Code, reapRec.Body.String())
	}
	if len(killer.tmuxKilled) != 1 || killer.tmuxKilled[0] != "claude-swarm-abc" {
		t.Errorf("expected tmux session killed, got %v", killer.tmuxKilled)
	}
	if len(killer.pidsKilled) != 2 {
		t.Errorf("expected both registered PIDs killed, got %v", killer.pidsKilled)
	}
}

func TestHandleReapTeammates_NoTokenConfigured_ServiceUnavailable(t *testing.T) {
	withAgentToken(t, "")
	reg := envregistry.New(nil)
	h := NewSwarmTeammateHandlers(reg, swarmapp.NewTeammateReapService(reg, &fakeReapKiller{}), "WS1")
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/swarm.reap-teammates", strings.NewReader(`{"registration_token":"whatever"}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleReapTeammates_WrongToken_Unauthorized(t *testing.T) {
	withAgentToken(t, "correct-token")
	reg := envregistry.New(nil)
	h := NewSwarmTeammateHandlers(reg, swarmapp.NewTeammateReapService(reg, &fakeReapKiller{}), "WS1")
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/swarm.reap-teammates", strings.NewReader(`{"registration_token":"wrong"}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleReapTeammates_RespectsOlderThanMinutes(t *testing.T) {
	withAgentToken(t, "correct-token")
	reg := envregistry.New(nil)
	reg.Record(envregistry.EnvRecord{EnvID: "fresh-fleet", Kind: envregistry.KindSwarmTeammate, Path: "1"})
	killer := &fakeReapKiller{}
	h := NewSwarmTeammateHandlers(reg, swarmapp.NewTeammateReapService(reg, killer), "WS1")
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/swarm.reap-teammates",
		strings.NewReader(`{"registration_token":"correct-token","older_than_minutes":1440}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if len(killer.tmuxKilled) != 0 {
		t.Errorf("a fresh fleet must survive a 24h older_than filter, got kills: %v", killer.tmuxKilled)
	}
	if rows := reg.List(envregistry.Filter{Kind: envregistry.KindSwarmTeammate}); len(rows) != 1 {
		t.Errorf("fresh fleet row must still be registered, got %d rows", len(rows))
	}
}
