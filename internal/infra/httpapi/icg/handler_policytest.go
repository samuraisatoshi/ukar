package icghttp

import (
	"context"
	"net/http"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ICGPolicyTestSvc is the policy-test sub-interface consumed by ICGPolicyTestHandlers.
type ICGPolicyTestSvc interface {
	TestPolicy(ctx context.Context, policyID string, fixture icgapp.PolicyFixture) (icgapp.PolicyTestResult, error)
	TestPolicyAll(ctx context.Context) (icgapp.PolicyTestSummary, error)
	FixtureSave(ctx context.Context, name, policyTested, expectedResult string, fixture icgapp.PolicyFixture) error
	FixtureList(ctx context.Context) ([]icgapp.SavedFixtureMeta, error)
}

// ICGPolicyTestHandlers wires the W5-4 icg.test-policy / icg.fixture-* tools into the HTTP mux.
type ICGPolicyTestHandlers struct {
	svc ICGPolicyTestSvc
}

func NewICGPolicyTestHandlers(svc ICGPolicyTestSvc) *ICGPolicyTestHandlers {
	return &ICGPolicyTestHandlers{svc: svc}
}

func (h *ICGPolicyTestHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/icg.test-policy", h.handleTestPolicy)
	mux.HandleFunc("POST /tools/icg.fixture-save", h.handleFixtureSave)
	mux.HandleFunc("POST /tools/icg.fixture-list", h.handleFixtureList)
}

// ─── icg.test-policy ────────────────────────────────────────────────────────

type policyTestReq struct {
	PolicyID    string               `json:"policy_id"`
	Fixture     *icgapp.PolicyFixture `json:"fixture,omitempty"`
	FixtureName string               `json:"fixture_name,omitempty"`
}

func (h *ICGPolicyTestHandlers) handleTestPolicy(w http.ResponseWriter, r *http.Request) {
	var req policyTestReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.PolicyID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "policy_id is required")
		return
	}

	// Regression mode: fixture_name="*" → run all saved fixtures.
	if req.FixtureName == "*" {
		summary, err := h.svc.TestPolicyAll(r.Context())
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		httputil.WriteJSON(w, http.StatusOK, summary)
		return
	}

	if req.Fixture == nil {
		httputil.WriteError(w, http.StatusBadRequest, "fixture is required (or set fixture_name=* for regression run)")
		return
	}

	result, err := h.svc.TestPolicy(r.Context(), req.PolicyID, *req.Fixture)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// ─── icg.fixture-save ───────────────────────────────────────────────────────

type fixtureSaveReq struct {
	Name           string              `json:"name"`
	PolicyTested   string              `json:"policy_tested"`
	ExpectedResult string              `json:"expected_result"`
	Fixture        icgapp.PolicyFixture `json:"fixture"`
}

func (h *ICGPolicyTestHandlers) handleFixtureSave(w http.ResponseWriter, r *http.Request) {
	var req fixtureSaveReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Name == "" || req.PolicyTested == "" {
		httputil.WriteError(w, http.StatusBadRequest, "name and policy_tested are required")
		return
	}
	if req.ExpectedResult != "pass" && req.ExpectedResult != "fail" {
		httputil.WriteError(w, http.StatusBadRequest, "expected_result must be 'pass' or 'fail'")
		return
	}
	if err := h.svc.FixtureSave(r.Context(), req.Name, req.PolicyTested, req.ExpectedResult, req.Fixture); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"saved": req.Name})
}

// ─── icg.fixture-list ───────────────────────────────────────────────────────

func (h *ICGPolicyTestHandlers) handleFixtureList(w http.ResponseWriter, r *http.Request) {
	metas, err := h.svc.FixtureList(r.Context())
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if metas == nil {
		metas = []icgapp.SavedFixtureMeta{}
	}
	httputil.WriteJSON(w, http.StatusOK, metas)
}
