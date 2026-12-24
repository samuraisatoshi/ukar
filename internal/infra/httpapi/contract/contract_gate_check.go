package contracthttp

import (
	"context"
	"errors"
	"net/http"

	appcontract "github.com/samuraisatoshi/ukar/internal/app/contract"
	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// GateEvaluator is the on-demand evaluation surface (CD-CONTRACT-C1),
// evaluated live against a hypothetical declared severity — unlike the
// deploy_preflight hook (CD-CONTRACT-C2), which replays a contract's already-
// published history instead.
type GateEvaluator interface {
	Evaluate(ctx context.Context, c domain.Contract, result appcontract.ChangeResult) (appcontract.GateResult, error)
}

// ContractGateCheckHandlers exposes EvolutionGateService (C1) on demand
// (CD-CONTRACT-D4) — a caller decides whether a hypothetical bump severity
// would be blocked BEFORE actually calling contract.register.
type ContractGateCheckHandlers struct {
	contracts domain.ContractRepository
	gate      GateEvaluator
}

// NewContractGateCheckHandlers constructs handlers.
func NewContractGateCheckHandlers(contracts domain.ContractRepository, gate GateEvaluator) *ContractGateCheckHandlers {
	return &ContractGateCheckHandlers{contracts: contracts, gate: gate}
}

// Register attaches the gate-check endpoint to mux.
func (h *ContractGateCheckHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/contract.gate-check", h.handleGateCheck)
}

type gateCheckReq struct {
	ContractID string `json:"contract_id"`
	Breaking   bool   `json:"breaking,omitempty"`
}

// gateCheckResp mirrors appcontract.GateResult with explicit boolean flags
// (blocked/advisory_only) instead of the Decision enum, so MCP callers don't
// need to know the internal string values.
type gateCheckResp struct {
	Blocked          bool     `json:"blocked"`
	AdvisoryOnly     bool     `json:"advisory_only"`
	Evidence         []string `json:"evidence"`
	ConsumerCount    int      `json:"consumer_count"`
	SuggestedVersion string   `json:"suggested_version,omitempty"`
	Plan             string   `json:"plan,omitempty"`
}

func (h *ContractGateCheckHandlers) handleGateCheck(w http.ResponseWriter, r *http.Request) {
	var req gateCheckReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ContractID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "contract_id is required")
		return
	}

	c, err := h.contracts.Get(r.Context(), req.ContractID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			httputil.WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	result, err := h.gate.Evaluate(r.Context(), c, appcontract.ChangeResult{Changed: true, Breaking: req.Breaking})
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	httputil.WriteJSON(w, http.StatusOK, gateCheckResp{
		Blocked:          result.Decision == appcontract.GateBlocked,
		AdvisoryOnly:     result.Decision == appcontract.GateAdvisory,
		Evidence:         result.Evidence,
		ConsumerCount:    result.ConsumerCount,
		SuggestedVersion: result.SuggestedVersion,
		Plan:             result.Plan,
	})
}
