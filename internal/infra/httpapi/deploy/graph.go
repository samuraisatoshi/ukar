package deployhttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"errors"
	"net/http"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

type graphValidateReq struct {
	WorkspaceDir string `json:"workspace_dir"`
}

type graphValidateOKResp struct {
	OK          bool     `json:"ok"`
	EntityCount int      `json:"entity_count"`
	Order       []string `json:"order"`
}

type graphValidateErrItem struct {
	EntityID string `json:"entity_id"`
	Code     string `json:"code"`
	Message  string `json:"message"`
	Fatal    bool   `json:"fatal"`
}

type graphValidateErrResp struct {
	OK     bool                   `json:"ok"`
	Errors []graphValidateErrItem `json:"errors"`
}

func (h *DeployHandlers) handleGraphValidate(w http.ResponseWriter, r *http.Request) {
	var req graphValidateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceDir == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_dir is required")
		return
	}

	graph, err := h.d.Graph.Load(req.WorkspaceDir)
	if err != nil {
		if errors.Is(err, depapp.ErrDeployFileNotFound) {
			httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if problems := h.d.Graph.Validate(graph); len(problems) > 0 {
		items := make([]graphValidateErrItem, 0, len(problems))
		for _, p := range problems {
			items = append(items, graphValidateErrItem{
				EntityID: p.EntityID,
				Code:     p.Code,
				Message:  p.Message,
				Fatal:    true,
			})
		}
		httputil.WriteJSON(w, http.StatusUnprocessableEntity, graphValidateErrResp{OK: false, Errors: items})
		return
	}

	order, err := graph.TopologicalSort()
	if err != nil {
		if errors.Is(err, deploy.ErrCyclicDependency) {
			httputil.WriteJSON(w, http.StatusUnprocessableEntity, graphValidateErrResp{
				OK: false,
				Errors: []graphValidateErrItem{{
					EntityID: "",
					Code:     "cyclic-dependency",
					Message:  err.Error(),
					Fatal:    true,
				}},
			})
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	httputil.WriteJSON(w, http.StatusOK, graphValidateOKResp{
		OK:          true,
		EntityCount: graph.Len(),
		Order:       order,
	})
}
