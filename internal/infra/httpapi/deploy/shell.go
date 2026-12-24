package deployhttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
)

// DeployShellSvc is the shell-generation use-case surface used by the HTTP layer.
type DeployShellSvc interface {
	Generate(input depapp.ShellGenInput) (*depapp.ShellGenOutput, error)
}

type shellGenReq struct {
	WorkspaceDir     string `json:"workspace_dir"`
	OutputDir        string `json:"output_dir"`
	ProjectID        string `json:"project_id"`
	Region           string `json:"region"`
	ArtifactRegistry string `json:"artifact_registry"`
	DryRun           bool   `json:"dry_run"`
}

type shellGenResp struct {
	Deploy    string `json:"deploy"`
	Preflight string `json:"preflight"`
	Rollback  string `json:"rollback"`
}

func (h *DeployHandlers) handleShellGenerate(w http.ResponseWriter, r *http.Request) {
	var req shellGenReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceDir == "" || req.ProjectID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_dir and project_id are required")
		return
	}
	out, err := h.d.Shell.Generate(depapp.ShellGenInput{
		WorkspaceDir:     req.WorkspaceDir,
		OutputDir:        req.OutputDir,
		ProjectID:        req.ProjectID,
		Region:           req.Region,
		ArtifactRegistry: req.ArtifactRegistry,
		DryRun:           req.DryRun,
	})
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, shellGenResp{
		Deploy:    out.DeployScript,
		Preflight: out.PreflightScript,
		Rollback:  out.RollbackScript,
	})
}
