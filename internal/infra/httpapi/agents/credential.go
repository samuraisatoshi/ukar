package agentshttp

import (
	"net/http"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/peercred"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// CredentialHandlers issues durable A2A identity credentials (EP-123 W1,
// CD-1272). The endpoint is the credential bootstrap path: it is authorized by
// the kernel-verified peer identity (peercred, CD-1277), so it is only usable
// over the authenticated Unix-domain-socket channel — a loopback-TCP caller
// carries no peer credential and is refused. This is purely additive: no
// existing endpoint's behavior changes.
type CredentialHandlers struct {
	svc      *appregistry.IdentityCredentialService
	ownerUID int
}

// NewCredentialHandlers builds the handler. ownerUID is the fleet-owner UID
// (os.Getuid of the ukar-core process) — the only peer permitted to bootstrap.
func NewCredentialHandlers(svc *appregistry.IdentityCredentialService, ownerUID int) *CredentialHandlers {
	return &CredentialHandlers{svc: svc, ownerUID: ownerUID}
}

// Register wires POST /tools/agent.credential-bootstrap.
func (h *CredentialHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/agent.credential-bootstrap", h.handleBootstrap)
}

type credentialBootstrapReq struct {
	WorkspaceID string `json:"workspace_id"`
	Alias       string `json:"alias"`
}

type credentialBootstrapResp struct {
	Secret    string `json:"secret"`
	RotatesAt string `json:"rotates_at"`
}

// handleBootstrap mints (or rotates) the credential for the caller's declared
// (workspace_id, alias) and returns the plaintext once. Requires a
// peercred-authenticated connection from the fleet-owner UID.
func (h *CredentialHandlers) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "credential service unavailable")
		return
	}
	if !peercred.AuthorizeBootstrap(r.Context(), h.ownerUID) {
		httputil.WriteError(w, http.StatusForbidden,
			"credential bootstrap requires the authenticated local channel (Unix socket); loopback TCP is not authorized")
		return
	}
	var req credentialBootstrapReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.Alias == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id and alias are required")
		return
	}
	secret, rec, err := h.svc.Issue(r.Context(), req.WorkspaceID, req.Alias)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, credentialBootstrapResp{
		Secret:    secret,
		RotatesAt: rec.RotatesAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	})
}
