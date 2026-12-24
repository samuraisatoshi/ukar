package deployhttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"
	"os"

	infraDeploy "github.com/samuraisatoshi/ukar/internal/infra/deploy"
)

// DeployContainerHandlers exposes the 4 deploy-container endpoints.
type DeployContainerHandlers struct{}

func NewDeployContainerHandlers() *DeployContainerHandlers {
	return &DeployContainerHandlers{}
}

func (h *DeployContainerHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/deploy-container-generate", h.handleGenerate)
	mux.HandleFunc("POST /tools/deploy-container-push", h.handlePush)
	mux.HandleFunc("POST /tools/deploy-container-run", h.handleRun)
	mux.HandleFunc("POST /tools/deploy-cloudrun-spec", h.handleCloudRunSpec)
}

// ── deploy-container-generate ─────────────────────────────────────────────────

type deployContainerGenerateReq struct {
	OutputDir   string `json:"output_dir"`
	ServiceName string `json:"service_name,omitempty"`
	BucketName  string `json:"bucket_name,omitempty"`
	RepoRoot    string `json:"repo_root,omitempty"`
}

type deployContainerGenerateResp struct {
	DockerfilePath    string   `json:"dockerfile_path"`
	EntrypointPath    string   `json:"entrypoint_path"`
	DockerignorePath  string   `json:"dockerignore_path"`
	EntrypointSha256  string   `json:"entrypoint_sha256"`
	BuildContextAudit []string `json:"build_context_audit"`
}

func (h *DeployContainerHandlers) handleGenerate(w http.ResponseWriter, r *http.Request) {
	var req deployContainerGenerateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.OutputDir == "" {
		httputil.WriteError(w, http.StatusBadRequest, "output_dir is required")
		return
	}
	repoRoot := req.RepoRoot
	if repoRoot == "" {
		repoRoot, _ = os.Getwd()
	}
	result, err := infraDeploy.GenerateContainer(infraDeploy.ContainerGenerateRequest{
		OutputDir:   req.OutputDir,
		RepoRoot:    repoRoot,
		ServiceName: req.ServiceName,
		BucketName:  req.BucketName,
	})
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, deployContainerGenerateResp{
		DockerfilePath:    result.DockerfilePath,
		EntrypointPath:    result.EntrypointPath,
		DockerignorePath:  result.DockerignorePath,
		EntrypointSha256:  result.EntrypointSha256,
		BuildContextAudit: result.BuildContextAudit,
	})
}

// ── deploy-container-push ─────────────────────────────────────────────────────

type deployContainerPushReq struct {
	OutputDir    string `json:"output_dir,omitempty"`
	WorkspaceDir string `json:"workspace_dir,omitempty"`
	Tag          string `json:"tag"`
	Registry     string `json:"registry"`
	BuilderSA    string `json:"builder_sa"`
	Preview      bool   `json:"preview,omitempty"`
}

func (h *DeployContainerHandlers) handlePush(w http.ResponseWriter, r *http.Request) {
	var req deployContainerPushReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Tag == "" || req.Registry == "" || req.BuilderSA == "" {
		httputil.WriteError(w, http.StatusBadRequest, "tag, registry, and builder_sa are required")
		return
	}
	outputDir := req.OutputDir
	if outputDir == "" {
		outputDir = req.WorkspaceDir
	}
	if outputDir == "" {
		outputDir, _ = os.Getwd()
	}

	adapter := infraDeploy.NewGcloudPushAdapter("")
	result, preview, err := adapter.Push(r.Context(), infraDeploy.ContainerPushParams{
		OutputDir: outputDir,
		Tag:       req.Tag,
		Registry:  req.Registry,
		BuilderSA: req.BuilderSA,
		Preview:   req.Preview,
	})
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if preview != nil {
		httputil.WriteJSON(w, http.StatusOK, preview)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// ── deploy-container-run ──────────────────────────────────────────────────────

type deployContainerRunReq struct {
	JobName        string `json:"job_name"`
	ImageDigest    string `json:"image_digest"`
	Environment    string `json:"environment,omitempty"`
	TriggeredBy    string `json:"triggered_by"`
	WorkspaceDir   string `json:"workspace_dir,omitempty"`
	JobSpecPath    string `json:"job_spec_path,omitempty"`
	PollIntervalMs int64  `json:"poll_interval_ms,omitempty"`
	TimeoutMs      int64  `json:"timeout_ms,omitempty"`
}

func (h *DeployContainerHandlers) handleRun(w http.ResponseWriter, r *http.Request) {
	var req deployContainerRunReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.JobName == "" || req.ImageDigest == "" {
		httputil.WriteError(w, http.StatusBadRequest, "job_name and image_digest are required")
		return
	}

	runner := infraDeploy.NewCloudRunJobRunner("")
	result, err := runner.Run(r.Context(), infraDeploy.ContainerRunParams{
		JobName:        req.JobName,
		ImageDigest:    req.ImageDigest,
		Environment:    req.Environment,
		TriggeredBy:    req.TriggeredBy,
		JobSpecPath:    req.JobSpecPath,
		PollIntervalMs: req.PollIntervalMs,
		TimeoutMs:      req.TimeoutMs,
	})
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// ── deploy-cloudrun-spec ──────────────────────────────────────────────────────

type deployCloudRunSpecReq struct {
	OutputDir           string   `json:"output_dir"`
	JobName             string   `json:"job_name"`
	ProjectID           string   `json:"project_id"`
	Region              string   `json:"region"`
	ImageDigest         string   `json:"image_digest"`
	ServiceAccountEmail string   `json:"service_account_email"`
	Environment         string   `json:"environment"`
	Secrets             []string `json:"secrets,omitempty"`
	VPCConnector        string   `json:"vpc_connector,omitempty"`
}

func (h *DeployContainerHandlers) handleCloudRunSpec(w http.ResponseWriter, r *http.Request) {
	var req deployCloudRunSpecReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.OutputDir == "" || req.JobName == "" || req.ProjectID == "" || req.ImageDigest == "" || req.ServiceAccountEmail == "" || req.Environment == "" {
		httputil.WriteError(w, http.StatusBadRequest, "output_dir, job_name, project_id, image_digest, service_account_email, environment are required")
		return
	}

	result, err := infraDeploy.GenerateCloudRunSpec(infraDeploy.CloudRunSpecParams{
		OutputDir:           req.OutputDir,
		JobName:             req.JobName,
		ProjectID:           req.ProjectID,
		Region:              req.Region,
		ImageDigest:         req.ImageDigest,
		ServiceAccountEmail: req.ServiceAccountEmail,
		Environment:         req.Environment,
		Secrets:             req.Secrets,
		VPCConnector:        req.VPCConnector,
	})
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
