package agentshttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/peercred"
)

// CD-A2A-ANNOUNCE-IMPLICIT-ALIAS: an announce that names no alias takes the workspace default
// alias only as a default. Decision matrix: row held by another live session never shares the
// alias; a free, expired or own row with a credential needs the secret to be granted, joins
// without the alias when no secret is presented, and is denied when a wrong one is presented;
// an explicit alias and the trusted channel keep their rules.

const (
	testWS       = "WS1"
	testResident = "resident"
	testSecret   = "s3cret"
)

// secretStub holds the credentials of identities as "workspace|alias" -> secret.
type secretStub map[string]string

func (s secretStub) HasCredential(_ context.Context, ws, alias string) (bool, error) {
	_, ok := s[ws+"|"+alias]
	return ok, nil
}

func (s secretStub) Verify(_ context.Context, ws, alias, secret string) (bool, error) {
	want, ok := s[ws+"|"+alias]
	return ok && secret != "" && secret == want, nil
}

func newRosterServer(t *testing.T, ttl time.Duration, creds secretStub) (*appregistry.SessionRoster, *http.ServeMux) {
	t.Helper()
	roster := appregistry.NewSessionRoster(ttl)
	gate := appregistry.NewIdentityGate(appregistry.EnforceEnforce, creds)
	h := NewAgentRosterHandlers(roster, nil, func(string) string { return testResident }).WithIdentityGate(gate)
	mux := http.NewServeMux()
	h.Register(mux)
	return roster, mux
}

type announceAnswer struct {
	Code      int
	SessionID string `json:"session_id"`
	Alias     string `json:"alias"`
	Notice    string `json:"notice"`
	Body      string
}

func post(mux *http.ServeMux, route, body, secret string, trusted bool) announceAnswer {
	req := httptest.NewRequest("POST", route, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		req.Header.Set(identitySecretHeader, secret)
	}
	if trusted {
		req = req.WithContext(peercred.WithContext(req.Context(), peercred.PeerCred{OK: true, UID: os.Getuid()}))
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	ans := announceAnswer{Code: rec.Code, Body: rec.Body.String()}
	_ = json.Unmarshal(rec.Body.Bytes(), &ans)
	return ans
}

func announce(mux *http.ServeMux, session, alias, secret string, trusted bool) announceAnswer {
	body := `{"session_id":"` + session + `","workspace_id":"` + testWS + `","client":"opencode"`
	if alias != "" {
		body += `,"alias":"` + alias + `"`
	}
	return post(mux, "/tools/agent.roster-announce", body+"}", secret, trusted)
}

func withCredential() secretStub { return secretStub{testWS + "|" + testResident: testSecret} }

func TestAnnounce_ImplicitAlias_HeldByAnotherLiveSession_JoinsWithoutAlias(t *testing.T) {
	roster, mux := newRosterServer(t, time.Minute, withCredential())
	if a := announce(mux, "claude-1", "", testSecret, false); a.Code != 200 || a.Alias != testResident {
		t.Fatalf("the resident must get the default alias: %+v", a)
	}

	for _, secret := range []string{"", testSecret} {
		b := announce(mux, "opencode-1", "", secret, false)
		if b.Code != 200 {
			t.Fatalf("secret %q: a taken default alias must not reject the session, got %d %s", secret, b.Code, b.Body)
		}
		if b.Alias != "" {
			t.Errorf("secret %q: the alias is never shared, got %q", secret, b.Alias)
		}
		if !strings.Contains(b.Notice, testResident) || !strings.Contains(b.Notice, "agent.iam") {
			t.Errorf("secret %q: the notice must name the alias and say how to choose another, got %q", secret, b.Notice)
		}
	}
	if got := len(roster.List()); got != 2 {
		t.Fatalf("both sessions must be in the roster, got %d", got)
	}
	if owner := roster.SessionAlias("claude-1"); owner != testResident {
		t.Errorf("the resident keeps its alias, got %q", owner)
	}
}

func TestAnnounce_ImplicitAlias_FreeRowWithCredential(t *testing.T) {
	_, mux := newRosterServer(t, time.Minute, withCredential())

	noSecret := announce(mux, "opencode-1", "", "", false)
	if noSecret.Code != 200 || noSecret.Alias != "" {
		t.Fatalf("no secret: must join without the alias, got %+v", noSecret)
	}
	if !strings.Contains(noSecret.Notice, identitySecretHeader) {
		t.Errorf("the notice must say which header presents the secret, got %q", noSecret.Notice)
	}

	if wrong := announce(mux, "opencode-2", "", "not-the-secret", false); wrong.Code != http.StatusForbidden {
		t.Fatalf("a secret that is presented and wrong is a failed authentication, got %d %s", wrong.Code, wrong.Body)
	}

	valid := announce(mux, "claude-1", "", testSecret, false)
	if valid.Code != 200 || valid.Alias != testResident || valid.Notice != "" {
		t.Fatalf("the valid secret must get the alias without a notice, got %+v", valid)
	}
}

func TestAnnounce_ImplicitAlias_NoCredential_Bootstraps(t *testing.T) {
	_, mux := newRosterServer(t, time.Minute, secretStub{})

	if a := announce(mux, "claude-1", "", "", false); a.Code != 200 || a.Alias != testResident || a.Notice != "" {
		t.Fatalf("a brand-new identity takes the default alias, got %+v", a)
	}
}

func TestAnnounce_ImplicitAlias_ExpiredOwner_RowIsClaimable(t *testing.T) {
	_, mux := newRosterServer(t, 40*time.Millisecond, withCredential())
	announce(mux, "claude-1", "", testSecret, false)
	time.Sleep(120 * time.Millisecond)

	if a := announce(mux, "claude-2", "", "", false); a.Code != 200 || a.Alias != "" || a.Notice == "" {
		t.Fatalf("an expired row still has a credential: no secret joins without the alias, got %+v", a)
	}
	if a := announce(mux, "claude-3", "", testSecret, false); a.Code != 200 || a.Alias != testResident {
		t.Fatalf("an expired row is taken by the valid secret, got %+v", a)
	}
}

func TestAnnounce_ImplicitAlias_SessionThatHoldsAnAlias_HeartbeatHasNoNotice(t *testing.T) {
	_, mux := newRosterServer(t, time.Minute, withCredential())
	announce(mux, "claude-1", "", testSecret, false)

	if a := announce(mux, "claude-1", "", "", false); a.Code != 200 || a.Alias != testResident || a.Notice != "" {
		t.Fatalf("a bare heartbeat of the holder keeps the alias and says nothing, got %+v", a)
	}
}

func TestAnnounce_ExplicitAlias_WithCredentialAndNoSecret_StillForbidden(t *testing.T) {
	_, mux := newRosterServer(t, time.Minute, withCredential())

	a := announce(mux, "opencode-1", testResident, "", false)
	if a.Code != http.StatusForbidden || !strings.Contains(a.Body, "identity claim rejected") {
		t.Fatalf("an explicit alias without the secret keeps the 403 and its reason, got %d %s", a.Code, a.Body)
	}
}

func TestAnnounce_TrustedChannel_KeepsItsExemption(t *testing.T) {
	_, mux := newRosterServer(t, time.Minute, withCredential())

	if a := announce(mux, "claude-1", "", "", true); a.Code != 200 || a.Alias != testResident {
		t.Fatalf("the trusted local channel binds its identity without the secret, got %+v", a)
	}
}

func TestAnnounce_ThenIam_DistinctAlias_Works(t *testing.T) {
	roster, mux := newRosterServer(t, time.Minute, withCredential())
	announce(mux, "claude-1", "", testSecret, false)
	announce(mux, "opencode-1", "", "", false)

	iam := post(mux, "/tools/agent.iam", `{"session_id":"opencode-1","alias":"resident@opencode"}`, "", false)
	if iam.Code != 200 {
		t.Fatalf("agent.iam with a distinct alias must work after such an announce, got %d %s", iam.Code, iam.Body)
	}
	if got := roster.SessionAlias("opencode-1"); got != "resident@opencode" {
		t.Errorf("alias after agent.iam = %q", got)
	}
}
