package contracthttp

import (
	"context"
	"errors"
	"net/http"

	appcontract "github.com/samuraisatoshi/ukar/internal/app/contract"
	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ContractIndexer reindexes a contract's canonical document into the RAG
// "contracts" namespace (CD-CONTRACT-F1) — invoked automatically whenever
// Register produces Changed=true, refreshing every chunk (including
// current_version metadata) so semantic search never surfaces a superseded
// version. Optional: nil disables reindexing entirely (backward-compatible).
type ContractIndexer interface {
	IndexContract(ctx context.Context, ownerWorkspaceID, content string, c domain.Contract) error
}

// contractRegisterErr maps domain/app errors to HTTP status codes.
func contractRegisterErr(err error) int {
	switch {
	case errors.Is(err, domain.ErrNotContractOwner):
		return http.StatusForbidden
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrEmptyContent),
		errors.Is(err, domain.ErrInvalidBumpSeverity),
		errors.Is(err, domain.ErrEmptyContractID),
		errors.Is(err, domain.ErrInvalidContractType),
		errors.Is(err, domain.ErrEmptyOwnerWorkspaceID),
		errors.Is(err, domain.ErrEmptyOwnerDomain),
		errors.Is(err, domain.ErrEmptyVaultPath),
		errors.Is(err, domain.ErrEmptyContentHash),
		errors.Is(err, domain.ErrVersionRegression),
		errors.Is(err, domain.ErrVersionHashMismatch):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

// ContractHandlers dispatches contract.register/get/list. It composes
// RegistrationService (CD-CONTRACT-B1) and NotificationService
// (CD-CONTRACT-B2) — it deliberately does NOT invoke EvolutionGateService
// (CD-CONTRACT-C1); the gate is consumed on-demand via contract.gate-check
// (D4) and deploy_preflight (C2), not inline on every register.
type ContractHandlers struct {
	registration *appcontract.RegistrationService
	notification *appcontract.NotificationService
	contracts    domain.ContractRepository
	indexer      ContractIndexer
}

// NewContractHandlers constructs handlers.
func NewContractHandlers(registration *appcontract.RegistrationService, notification *appcontract.NotificationService, contracts domain.ContractRepository) *ContractHandlers {
	return &ContractHandlers{registration: registration, notification: notification, contracts: contracts}
}

// WithIndexer sets the RAG reindexer (CD-CONTRACT-F1). Call after
// NewContractHandlers; omitting it disables automatic reindexing (nil-safe).
func (h *ContractHandlers) WithIndexer(idx ContractIndexer) *ContractHandlers {
	h.indexer = idx
	return h
}

// Register attaches the register/get/list endpoints to mux.
func (h *ContractHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/contract.register", h.handleRegister)
	mux.HandleFunc("POST /tools/contract.get", h.handleGet)
	mux.HandleFunc("POST /tools/contract.list", h.handleList)
}

type registerReq struct {
	OwnerWorkspaceID string `json:"owner_workspace_id"`
	OwnerDomain      string `json:"owner_domain"`
	ContractType     string `json:"contract_type"`
	VaultPath        string `json:"vault_path"`
	Content          string `json:"content"`
	DeclaredBump     string `json:"declared_bump"`
	Breaking         bool   `json:"breaking"`
	Notes            string `json:"notes"`
	LinkedSymbolFQN  string `json:"linked_symbol_fqn"`
	// RequiredEnv declares env keys per target service
	// (CD-CONTRACT-REQUIRED-ENV). Omitted = keep stored declaration; explicit
	// {} clears it via a content change (bump + changelog + evolution gate).
	RequiredEnv map[string][]string `json:"required_env,omitempty"`
}

// registerResp surfaces a notification failure without either swallowing it
// silently or failing the whole call — the contract itself already persisted
// successfully by the time notification runs (CD-CONTRACT-D1 scope doc).
type registerResp struct {
	Changed           bool   `json:"changed"`
	OldVersion        string `json:"old_version"`
	NewVersion        string `json:"new_version"`
	Breaking          bool   `json:"breaking"`
	NotificationError string `json:"notification_error,omitempty"`
	IndexError        string `json:"index_error,omitempty"`
}

func (h *ContractHandlers) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req registerReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.VaultPath == "" {
		httputil.WriteError(w, http.StatusBadRequest, "vault_path is required")
		return
	}

	// contract_id == vault_path: the vault document's own normalized path is
	// the stable ID (decision fixed since CD-CONTRACT-A1/B1 — no separate
	// contract_id field in the register request).
	result, err := h.registration.Register(r.Context(), appcontract.RegisterRequest{
		ContractID:       req.VaultPath,
		ContractType:     domain.ContractType(req.ContractType),
		OwnerWorkspaceID: req.OwnerWorkspaceID,
		OwnerDomain:      req.OwnerDomain,
		VaultPath:        req.VaultPath,
		Content:          req.Content,
		DeclaredBump:     domain.BumpSeverity(req.DeclaredBump),
		Breaking:         req.Breaking,
		Notes:            req.Notes,
		LinkedSymbolFQN:  req.LinkedSymbolFQN,
		RequiredEnv:      req.RequiredEnv,
	})
	if err != nil {
		httputil.WriteError(w, contractRegisterErr(err), err.Error())
		return
	}

	resp := registerResp{
		Changed: result.Changed, Breaking: result.Breaking,
		OldVersion: result.OldVersion.String(), NewVersion: result.NewVersion.String(),
	}
	if result.Changed {
		c, getErr := h.contracts.Get(r.Context(), req.VaultPath)
		if getErr != nil {
			resp.NotificationError = "could not reload contract to notify dependents: " + getErr.Error()
			resp.IndexError = "could not reload contract to reindex: " + getErr.Error()
		} else {
			if notifyErr := h.notification.NotifyDependents(r.Context(), c, result); notifyErr != nil {
				resp.NotificationError = notifyErr.Error()
			}
			if h.indexer != nil {
				if idxErr := h.indexer.IndexContract(r.Context(), req.OwnerWorkspaceID, req.Content, c); idxErr != nil {
					resp.IndexError = idxErr.Error()
				}
			}
		}
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

type getReq struct {
	ContractID string `json:"contract_id"`
}

func (h *ContractHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	var req getReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ContractID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "contract_id is required")
		return
	}
	c, err := h.contracts.Get(r.Context(), req.ContractID)
	if err != nil {
		httputil.WriteError(w, contractRegisterErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, c)
}

type listReq struct {
	OwnerWorkspaceID string `json:"owner_workspace_id"`
	ContractType     string `json:"contract_type"`
}

func (h *ContractHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req listReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	var (
		out []domain.Contract
		err error
	)
	switch {
	case req.OwnerWorkspaceID != "":
		out, err = h.contracts.ListByOwner(r.Context(), req.OwnerWorkspaceID)
	case req.ContractType != "":
		out, err = h.contracts.ListByType(r.Context(), domain.ContractType(req.ContractType))
	default:
		httputil.WriteError(w, http.StatusBadRequest, "owner_workspace_id or contract_type is required")
		return
	}
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, out)
}
