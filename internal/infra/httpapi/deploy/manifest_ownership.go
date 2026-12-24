package deployhttp

// manifest_ownership.go — EP-117 W3 facilitators: owner-gated ownership mutations
// (add-consumer, transfer-owner) and discovery queries (who-owns, owned-by,
// consumed-by). All go through h.manifest(r), so the authz decorator enforces
// ownership authority and read filtering.

import (
	"errors"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

type ownershipReq struct {
	Service   string `json:"service"`
	Env       string `json:"env"`
	Consumer  string `json:"consumer"`  // add-consumer
	NewOwner  string `json:"new_owner"` // transfer-owner
	Workspace string `json:"workspace"` // owned-by / consumed-by
}

// ownershipView is the slim ownership projection returned by who-owns.
// DelegatedWriters is included (post-review fix, 2026-08-29) so an emergency
// grant (Decision D) stays visible/discoverable via who-owns instead of being
// forgotten indefinitely — expiration/TTL remains explicitly out of scope.
type ownershipView struct {
	Service          string   `json:"service"`
	Env              string   `json:"env"`
	Owner            string   `json:"owner_workspace_id"`
	Consumers        []string `json:"consumers"`
	PlatformOwned    bool     `json:"platform_owned"`
	DelegatedWriters []string `json:"delegated_writers,omitempty"`
}

// handleManifestAddConsumer adds a consumer workspace to a manifest (owner-gated).
func (h *DeployHandlers) handleManifestAddConsumer(w http.ResponseWriter, r *http.Request) {
	var req ownershipReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.Consumer == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and consumer are required")
		return
	}
	svc := h.manifest(r)
	m, err := svc.Get(r.Context(), req.Service, deploy.Env(req.Env))
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	own := m.Ownership
	if !own.IsConsumer(req.Consumer) {
		own.Consumers = append(own.Consumers, req.Consumer)
	}
	res, err := svc.SetOwnership(r.Context(), req.Service, deploy.Env(req.Env), own)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toManifestDTO(maskManifestSecrets(res)))
}

// handleManifestTransferOwner reassigns the owning workspace (owner-gated).
func (h *DeployHandlers) handleManifestTransferOwner(w http.ResponseWriter, r *http.Request) {
	var req ownershipReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.NewOwner == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and new_owner are required")
		return
	}
	svc := h.manifest(r)
	m, err := svc.Get(r.Context(), req.Service, deploy.Env(req.Env))
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	own := m.Ownership
	own.OwnerWorkspaceID = req.NewOwner
	res, err := svc.SetOwnership(r.Context(), req.Service, deploy.Env(req.Env), own)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toManifestDTO(maskManifestSecrets(res)))
}

// handleManifestWhoOwns returns the ownership markers for a service+env.
func (h *DeployHandlers) handleManifestWhoOwns(w http.ResponseWriter, r *http.Request) {
	var req ownershipReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service is required")
		return
	}
	m, err := h.manifest(r).Get(r.Context(), req.Service, deploy.Env(req.Env))
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, ownershipView{
		Service: m.Service, Env: string(m.Env),
		Owner: m.OwnerWorkspaceID, Consumers: m.Consumers, PlatformOwned: m.PlatformOwned,
		DelegatedWriters: m.DelegatedWriters,
	})
}

// handleManifestOwnedBy lists manifests owned by the given workspace (or the
// requestor when workspace is omitted). Only manifests the caller may read appear.
func (h *DeployHandlers) handleManifestOwnedBy(w http.ResponseWriter, r *http.Request) {
	h.ownershipQuery(w, r, func(m deploy.Manifest, ws string) bool {
		return m.OwnerWorkspaceID == ws
	})
}

// handleManifestConsumedBy lists manifests consumed by the given workspace.
func (h *DeployHandlers) handleManifestConsumedBy(w http.ResponseWriter, r *http.Request) {
	h.ownershipQuery(w, r, func(m deploy.Manifest, ws string) bool {
		return m.IsConsumer(ws)
	})
}

// writeDelegationReq is the request body for deploy.manifest-set-write-delegation
// (Decision D, 2026-08-29). Unlike every other manifest mutation, this is
// authorized by ByHuman alone, never by the requestor's ownership — see
// authzManifestSvc.SetWriteDelegation.
type writeDelegationReq struct {
	Service             string `json:"service"`
	Env                 string `json:"env"`
	DelegateWorkspaceID string `json:"delegate_workspace_id"`
	Justification       string `json:"justification"`
	Grant               *bool  `json:"grant"` // nil defaults to true (grant); false revokes
	ByHuman             bool   `json:"by_human"`
}

// handleManifestSetWriteDelegation grants or revokes delegated write access to
// a non-owner workspace (Decision D, 2026-08-29) — the ONE exception to the
// EP-117 write hard-block. Requires explicit human approval (by_human=true):
// an agent can never self-grant or grant on the owner's behalf. justification
// is required so the grant is auditable in the manifest change trail even
// though it is not itself persisted onto the manifest.
func (h *DeployHandlers) handleManifestSetWriteDelegation(w http.ResponseWriter, r *http.Request) {
	var req writeDelegationReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" || req.DelegateWorkspaceID == "" || req.Justification == "" {
		httputil.WriteError(w, http.StatusBadRequest,
			"service, delegate_workspace_id, and justification are required")
		return
	}
	if !req.ByHuman {
		httputil.WriteError(w, http.StatusBadRequest,
			"cross-workspace write delegation requires explicit human approval (by_human=true)")
		return
	}
	if h.d.WorkspaceExistence != nil {
		ok, err := h.d.WorkspaceExistence.Exists(r.Context(), req.DelegateWorkspaceID)
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, "workspace existence check failed: "+err.Error())
			return
		}
		if !ok {
			httputil.WriteError(w, http.StatusNotFound, "delegate workspace not found: "+req.DelegateWorkspaceID)
			return
		}
	}
	svc := h.manifest(r)
	// platform-owned configs have no non-orchestrator delegate to grant: checkWrite
	// short-circuits on PlatformOwned before ever consulting DelegatedWriters, so a
	// grant here would persist silently and never actually unblock the delegate's
	// write (post-review fix, 2026-08-29). Reject loudly instead of a no-op 200.
	// A read error OTHER than not-found is surfaced explicitly (post-review fix,
	// NOVO-4) rather than silently falling through to the grant path — this guard
	// must not depend on Get failing open for a reason unrelated to "no manifest yet".
	// Uses rawManifest, NOT svc (post-review fix, NOVO-5): this endpoint is
	// deliberately not ownership-gated, so probing PlatformOwned must not run
	// through the authz decorator's CanRead — that would 403 exactly the
	// non-owner requestor this feature exists to unblock.
	existing, err := h.rawManifest(r).Get(r.Context(), req.Service, deploy.Env(req.Env))
	switch {
	case err != nil && !errors.Is(err, deploy.ErrNotFound):
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	case err == nil && existing.PlatformOwned:
		httputil.WriteError(w, http.StatusUnprocessableEntity,
			"cannot delegate write on a platform-owned config — only the orchestrator may write it")
		return
	}
	grant := true
	if req.Grant != nil {
		grant = *req.Grant
	}
	grantedBy, _ := h.requestorAndScope(r)
	res, err := svc.SetWriteDelegation(r.Context(), req.Service, deploy.Env(req.Env), req.DelegateWorkspaceID, grant, grantedBy, req.Justification)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	if h.d.Notifier != nil {
		change := "write delegation granted to " + req.DelegateWorkspaceID
		if !grant {
			change = "write delegation revoked for " + req.DelegateWorkspaceID
		}
		// res.OwnerWorkspaceID is empty for a legacy-unowned manifest (a case
		// authorizeMutation/CanRead explicitly support) — never notify an empty
		// recipient (post-review fix, 2026-08-29).
		recipients := []string{req.DelegateWorkspaceID}
		if res.OwnerWorkspaceID != "" {
			recipients = append(recipients, res.OwnerWorkspaceID)
		}
		h.d.Notifier.NotifyConsumers(r.Context(), recipients, req.Service, req.Env, change)
	}
	httputil.WriteJSON(w, http.StatusOK, toManifestDTO(maskManifestSecrets(res)))
}

// ownershipQuery lists readable manifests (all envs) matching pred against the
// target workspace (request.workspace, defaulting to the requestor).
func (h *DeployHandlers) ownershipQuery(w http.ResponseWriter, r *http.Request, pred func(deploy.Manifest, string) bool) {
	var req ownershipReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	target := req.Workspace
	if target == "" {
		target, _ = h.requestorAndScope(r)
	}
	all, err := h.manifest(r).List(r.Context(), deploy.Env(req.Env))
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	items := make([]ownershipView, 0, len(all))
	for _, m := range all {
		if pred(m, target) {
			items = append(items, ownershipView{
				Service: m.Service, Env: string(m.Env),
				Owner: m.OwnerWorkspaceID, Consumers: m.Consumers, PlatformOwned: m.PlatformOwned,
				DelegatedWriters: m.DelegatedWriters,
			})
		}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"workspace": target, "count": len(items), "items": items})
}
