package agentshttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domainagent "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/peercred"
)

type memSecretStore struct{ m map[string]domainagent.IdentitySecret }

func (s *memSecretStore) Get(_ context.Context, ws, alias string) (domainagent.IdentitySecret, error) {
	rec, ok := s.m[ws+"\x1f"+alias]
	if !ok {
		return domainagent.IdentitySecret{}, domainagent.ErrIdentitySecretNotFound
	}
	return rec, nil
}
func (s *memSecretStore) Put(_ context.Context, rec domainagent.IdentitySecret) error {
	s.m[rec.WorkspaceID+"\x1f"+rec.Alias] = rec
	return nil
}
func (s *memSecretStore) Delete(_ context.Context, ws, alias string) error {
	delete(s.m, ws+"\x1f"+alias)
	return nil
}

func newCredHandlers() *CredentialHandlers {
	svc := appregistry.NewIdentityCredentialService(&memSecretStore{m: map[string]domainagent.IdentitySecret{}}, nil, 0)
	return NewCredentialHandlers(svc, os.Getuid())
}

// CD-1272 AC3: without a peercred-authenticated connection (loopback TCP has
// none), the bootstrap endpoint refuses with 403 — impersonation over the
// unauthenticated channel is blocked.
func TestCredentialBootstrap_RefusedWithoutPeerCred(t *testing.T) {
	h := newCredHandlers()
	body := strings.NewReader(`{"workspace_id":"BACK-END","alias":"go-workers"}`)
	req := httptest.NewRequest(http.MethodPost, "/tools/agent.credential-bootstrap", body)
	rr := httptest.NewRecorder()

	h.handleBootstrap(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without peercred, got %d (%s)", rr.Code, rr.Body.String())
	}
}

// CD-1272 AC3: with a peercred matching the owner UID (as the UDS ConnContext
// would stamp), the endpoint mints and returns a secret.
func TestCredentialBootstrap_IssuesWithOwnerPeerCred(t *testing.T) {
	h := newCredHandlers()
	body := strings.NewReader(`{"workspace_id":"BACK-END","alias":"go-workers"}`)
	req := httptest.NewRequest(http.MethodPost, "/tools/agent.credential-bootstrap", body)
	ctx := peercred.WithContext(req.Context(), peercred.PeerCred{UID: os.Getuid(), PID: 123, OK: true})
	req = req.WithContext(ctx)
	rr := httptest.NewRecorder()

	h.handleBootstrap(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201 with owner peercred, got %d (%s)", rr.Code, rr.Body.String())
	}
	var resp credentialBootstrapResp
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode resp: %v", err)
	}
	if resp.Secret == "" || resp.RotatesAt == "" {
		t.Fatalf("response must carry secret and rotates_at, got %+v", resp)
	}
}

// CD-1272 AC3: a peercred from a different UID is refused — only the fleet owner
// may bootstrap.
func TestCredentialBootstrap_RefusedForeignUID(t *testing.T) {
	h := newCredHandlers()
	body := strings.NewReader(`{"workspace_id":"BACK-END","alias":"go-workers"}`)
	req := httptest.NewRequest(http.MethodPost, "/tools/agent.credential-bootstrap", body)
	ctx := peercred.WithContext(req.Context(), peercred.PeerCred{UID: os.Getuid() + 1, PID: 123, OK: true})
	req = req.WithContext(ctx)
	rr := httptest.NewRecorder()

	h.handleBootstrap(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for foreign UID, got %d", rr.Code)
	}
}
