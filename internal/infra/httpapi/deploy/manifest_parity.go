package deployhttp

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// handleManifestParity reports cross-env manifest key-parity violations across
// all services/envs. Ok=false when any env is missing a key present in a peer
// env of the same service (EP-115 W2). Read-only.
func (h *DeployHandlers) handleManifestParity(w http.ResponseWriter, r *http.Request) {
	manifests, err := h.manifest(r).List(r.Context(), "")
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, deploy.CheckKeyParity(manifests))
}

// handleManifestConsumerParity reports cross-component ownership problems
// (EP-117 W4): ownership collisions and consumer-affecting key drift. Read-only.
func (h *DeployHandlers) handleManifestConsumerParity(w http.ResponseWriter, r *http.Request) {
	manifests, err := h.manifest(r).List(r.Context(), "")
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, deploy.CheckOwnershipParity(manifests))
}
