package iachttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/adoops"
)

// ADOTestPlanHandlers serves the 5 azure-testplan-* and azure-testcase-* endpoints.
type ADOTestPlanHandlers struct{ client adoops.ADOOpsClient }

// NewADOTestPlanHandlers constructs handlers backed by client.
func NewADOTestPlanHandlers(client adoops.ADOOpsClient) *ADOTestPlanHandlers {
	return &ADOTestPlanHandlers{client: client}
}

// Register attaches test plan endpoints to mux.
func (h *ADOTestPlanHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/azure-testplan-create", h.handleCreate)
	mux.HandleFunc("POST /tools/azure-testplan-list", h.handleList)
	mux.HandleFunc("POST /tools/azure-testrun-create", h.handleRunCreate)
	mux.HandleFunc("POST /tools/azure-testrun-update", h.handleRunUpdate)
	mux.HandleFunc("POST /tools/azure-testcase-list", h.handleCaseList)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type testPlanCreateReq struct {
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
}

type testPlanListReq struct {
	ProjectID string `json:"project_id"`
}

type testRunCreateReq struct {
	ProjectID string `json:"project_id"`
	PlanID    int    `json:"plan_id"`
	Name      string `json:"name"`
}

type testRunUpdateReq struct {
	ProjectID string `json:"project_id"`
	RunID     int    `json:"run_id"`
	State     string `json:"state"`
}

type testCaseListReq struct {
	ProjectID string `json:"project_id"`
	PlanID    int    `json:"plan_id"`
	SuiteID   int    `json:"suite_id"`
}

// ── Handlers ─────────────────────────────────────────────────────────────────

func (h *ADOTestPlanHandlers) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req testPlanCreateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ProjectID == "" || req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "project_id and name are required")
		return
	}
	plan, err := h.client.CreateTestPlan(r.Context(), req.ProjectID, req.Name)
	if err != nil {
		httputil.WriteError(w, adoOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, plan)
}

func (h *ADOTestPlanHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req testPlanListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ProjectID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "project_id is required")
		return
	}
	plans, err := h.client.ListTestPlans(r.Context(), req.ProjectID)
	if err != nil {
		httputil.WriteError(w, adoOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"plans": plans, "count": len(plans)})
}

func (h *ADOTestPlanHandlers) handleRunCreate(w http.ResponseWriter, r *http.Request) {
	var req testRunCreateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ProjectID == "" || req.PlanID == 0 || req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "project_id, plan_id and name are required")
		return
	}
	run, err := h.client.CreateTestRun(r.Context(), req.ProjectID, req.PlanID, req.Name)
	if err != nil {
		httputil.WriteError(w, adoOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, run)
}

func (h *ADOTestPlanHandlers) handleRunUpdate(w http.ResponseWriter, r *http.Request) {
	var req testRunUpdateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ProjectID == "" || req.RunID == 0 || req.State == "" {
		httputil.WriteError(w, http.StatusBadRequest, "project_id, run_id and state are required")
		return
	}
	run, err := h.client.UpdateTestRun(r.Context(), req.ProjectID, req.RunID, adoops.TestRunState(req.State))
	if err != nil {
		httputil.WriteError(w, adoOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, run)
}

func (h *ADOTestPlanHandlers) handleCaseList(w http.ResponseWriter, r *http.Request) {
	var req testCaseListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ProjectID == "" || req.PlanID == 0 || req.SuiteID == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "project_id, plan_id and suite_id are required")
		return
	}
	cases, err := h.client.ListTestCases(r.Context(), req.ProjectID, req.PlanID, req.SuiteID)
	if err != nil {
		httputil.WriteError(w, adoOpsErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"cases": cases, "count": len(cases)})
}
