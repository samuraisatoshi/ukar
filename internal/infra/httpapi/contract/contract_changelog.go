package contracthttp

import (
	"errors"
	"net/http"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ContractChangelogHandlers exposes the append-only version history of a
// contract — the audit trail (CD-CONTRACT-D3) that lets any stakeholder
// reconstruct a contract's evolution without git blame or memory.
type ContractChangelogHandlers struct {
	contracts domain.ContractRepository
}

// NewContractChangelogHandlers constructs handlers.
func NewContractChangelogHandlers(contracts domain.ContractRepository) *ContractChangelogHandlers {
	return &ContractChangelogHandlers{contracts: contracts}
}

// Register attaches the changelog endpoint to mux.
func (h *ContractChangelogHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/contract.changelog", h.handleChangelog)
}

type changelogReq struct {
	ContractID string `json:"contract_id"`
}

// changelogEntry is the slim response shape — version metadata only, never
// the full content of each version (CD-CONTRACT-D3 scope doc: full content
// is reachable via vault_path + git history if ever needed).
type changelogEntry struct {
	Version     string    `json:"version"`
	ContentHash string    `json:"content_hash"`
	Breaking    bool      `json:"breaking"`
	Notes       string    `json:"notes"`
	CreatedAt   time.Time `json:"created_at"`
}

func (h *ContractChangelogHandlers) handleChangelog(w http.ResponseWriter, r *http.Request) {
	var req changelogReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ContractID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "contract_id is required")
		return
	}

	// Distinguish "contract doesn't exist" (404) from "exists but no history"
	// (should be impossible per the RegistrationService invariant — every
	// registration writes at least one version entry — but Get first makes the
	// 404 explicit rather than a silently empty array).
	if _, err := h.contracts.Get(r.Context(), req.ContractID); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			httputil.WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	versions, err := h.contracts.ListVersions(r.Context(), req.ContractID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]changelogEntry, len(versions))
	for i, v := range versions {
		out[i] = changelogEntry{
			Version: v.Version.String(), ContentHash: v.ContentHash,
			Breaking: v.Breaking, Notes: v.Notes, CreatedAt: v.CreatedAt,
		}
	}
	httputil.WriteJSON(w, http.StatusOK, out)
}
