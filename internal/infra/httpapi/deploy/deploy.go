package deployhttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"context"
	"errors"
	"net/http"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

// ---------------------------------------------------------------------------
// Service ports — local interfaces let tests inject fakes without depending on
// concrete depapp service construction.
// ---------------------------------------------------------------------------

// DeployPipelineSvc is the pipeline lifecycle surface.
type DeployPipelineSvc interface {
	Init(ctx context.Context, id, service, version string, env deploy.Env) (deploy.Pipeline, error)
	Promote(ctx context.Context, id string) (deploy.Pipeline, error)
	Rollback(ctx context.Context, id string) (deploy.Pipeline, error)
	Retry(ctx context.Context, id string) (deploy.Pipeline, error)
	Status(ctx context.Context, id string) (deploy.Pipeline, error)
	History(ctx context.Context, id string) ([]deploy.PipelineEvent, error)
}

// DeployGateSvc is the gate management surface.
type DeployGateSvc interface {
	Open(ctx context.Context, pipelineID string, stage deploy.Stage, name string) (deploy.Gate, error)
	Pass(ctx context.Context, pipelineID string, stage deploy.Stage, name, evidence string) (deploy.Gate, error)
	Fail(ctx context.Context, pipelineID string, stage deploy.Stage, name, evidence string) (deploy.Gate, error)
	Skip(ctx context.Context, pipelineID string, stage deploy.Stage, name, evidence string) (deploy.Gate, error)
	List(ctx context.Context, pipelineID string) ([]deploy.Gate, error)
	Blocking(ctx context.Context, pipelineID string) ([]deploy.Gate, error)
}

// DeployReconcileSvc delegates manifest reconciliation to a cloud adapter.
type DeployReconcileSvc interface {
	Reconcile(ctx context.Context, service string, env deploy.Env) (deploy.ReconcileResult, error)
}

// DeployGenSvc renders manifests and pipeline skeletons deterministically.
type DeployGenSvc interface {
	RenderManifest(m deploy.Manifest) string
	RenderPipelineSkeleton(m deploy.Manifest) string
}

// DeployVizSvc produces Mermaid diagram strings from deploy domain values.
type DeployVizSvc interface {
	PipelineTopology(p deploy.Pipeline) string
	GateDashboard(gates []deploy.Gate) string
}

// ---------------------------------------------------------------------------
// DeployHandlers
// ---------------------------------------------------------------------------

// IaCConfigChecker is an optional dependency for registry-first gates.
// When wired, mutation handlers verify a governance entry exists in the
// IaC config registry before persisting manifest changes. Nil disables gates.
type IaCConfigChecker interface {
	HasEntry(ctx context.Context, name, env string) (bool, error)
}

// DeployDeps bundles every dependency DeployHandlers needs.
type DeployDeps struct {
	// Manifest is the boot-scoped fallback manifest service. It is used only when
	// ManifestFactory is nil (e.g. in unit tests that inject a fake directly).
	Manifest DeployManifestSvc
	// ManifestFactory, when set, builds a manifest service scoped per request to the
	// governance workspace (component→orchestrator via Workspaces). It takes
	// precedence over Manifest so deploy manifests are no longer boot-bound to a
	// single workspace (EP-117 W0).
	ManifestFactory func(scope string) DeployManifestSvc
	// Workspaces resolves the governance scope for the request's workspace. Nil →
	// the raw request workspace (X-Ukar-Workspace / boot) is used unchanged.
	Workspaces GovernanceScoper
	// BootWorkspaceID is the default workspace when a request carries no
	// X-Ukar-Workspace header (same fallback used across the HTTP layer).
	BootWorkspaceID string
	// Notifier, when set, receives consumer change notifications when a shared
	// config's ownership/consumers change (EP-117 W4). Best-effort.
	Notifier  ConsumerNotifier
	Pipeline  DeployPipelineSvc
	Gate      DeployGateSvc
	Reconcile DeployReconcileSvc
	Gen       DeployGenSvc
	Viz       DeployVizSvc
	Shell     DeployShellSvc
	Graph     deploy.EntityGraphRepo
	Log       DeployLogSvc
	// ManifestChanges is the audit trail of manifest changes (CD-DEPLOY-MANIFEST-SET-SA).
	// The ops set-sa and remove-sa change no manifest while it is nil.
	ManifestChanges depapp.ManifestChangeLog
	// IaCConfig is optional and boot-bound. When set, add-env-var / add-service /
	// add-subscription gate on a governance entry in the IaC registry. Prefer
	// IaCConfigFactory for correct per-request workspace scoping (used by tests).
	IaCConfig IaCConfigChecker
	// IaCConfigFactory, when set, builds the IaC governance checker scoped to the
	// request workspace (X-Ukar-Workspace) — the same scope iac_config-manage writes
	// to. Takes precedence over IaCConfig, whose boot-bound scope caused a false 422
	// for federated (non-boot) workspaces (CD-1238).
	IaCConfigFactory func(workspace string) IaCConfigChecker
	// ReverseEngineer is optional (EP-115 W1). When set, deploy.reverse-engineer
	// reads live Cloud Run config and audits it against the env manifests.
	ReverseEngineer DeployReverseEngineerSvc
	// ReverseEngineerFactory, when set, builds a reverse-engineer service scoped
	// per request to the governance workspace — the same scoping as
	// ManifestFactory (component→orchestrator), NOT the raw-workspace scoping of
	// IaCConfigFactory. Receives the requestor too so the wiring can apply the
	// EP-117 read filter (CanRead) — a component must not see sibling services'
	// env-key inventory. Takes precedence over ReverseEngineer, whose boot-bound
	// manifest repo made scans read the default workspace's manifests regardless
	// of X-Ukar-Workspace (CD-DEPLOY-REVENG-WS-SCOPE).
	ReverseEngineerFactory func(requestor, scope string) DeployReverseEngineerSvc
	// RunbookCompileFactory, when set, builds the deploy.runbook-compile service
	// per request (same governance scoping + EP-117 read filter as the
	// reverse-engineer). nil = compiler not configured (503).
	RunbookCompileFactory func(requestor, scope string) DeployRunbookCompileSvc
	// Config is optional (EP-115 W5). When set, preflight blocks the deploy on
	// any infra-derived manifest key that cannot be resolved from the ICG graph.
	Config ConfigResolver
	// ContractGate is optional (CD-CONTRACT-C2). When set, preflight reports
	// canonical-contract evolution-gate findings for the workspace as an
	// additional, non-blocking check — nil skips the check unchanged.
	ContractGate ContractGateSvc
	// CloudPreflightFactory is optional (CD-DEPLOY-PREFLIGHT-CLOUD W2). When
	// set and service+env are supplied, preflight runs the 5 cloud-real checks
	// (deploy.CloudPreflight port) against the project resolved for the env
	// from the scope workspace's CloudProjects registry. Same governance
	// scoping as RunbookCompileFactory. nil = cloud checks report skip.
	CloudPreflightFactory func(requestor, scope string) (deploy.CloudPreflight, CloudProjectResolver)
	// PreflightGate is optional (CD-DEPLOY-PREFLIGHT-CLOUD W2-03). When set and
	// a pipeline_id is supplied, the preflight outcome is recorded as the
	// canonical `preflight` gate of the pipeline: fail blocks Promote until a
	// green re-run or an audited deploy_gate-skip. nil = no gate recording.
	PreflightGate PreflightGateRecorder
	// RequiredEnv is optional (CD-CONTRACT-REQUIRED-ENV). When set and
	// service+env are supplied, preflight runs the blocking
	// contract-required-env check: env keys canonical contracts declare for
	// the service must be present in the manifest. nil = check reports skip.
	RequiredEnv ContractRequiredEnvSvc
	// Ladder is optional (CD-DEPLOY-ENV-LADDER W4). When set, resolves the
	// workspace's promotion corridor (workspace Envs `promotion_ladder`) —
	// consumed by manifest-target-set enforcement and the parity peer
	// scoping. nil = the UKAR default corridor dev→qa→staging→prod.
	Ladder PromotionLadderResolver
	// ParamRegistryFactory is optional (CD-DEPLOY-PARAM-REGISTRY-INGEST).
	// When set, deploy.param-ingest apply=true upserts the parsed parameters
	// into the iac_config registry of the REQUEST's raw workspace (same
	// scoping as IaCConfigFactory — the registry the caller governs). nil =
	// ingest is report-only (503 on apply).
	ParamRegistryFactory func(workspace string) ParamRegistryUpserter

	// SharedResourceFactory is optional (CD-SHARED-RESOURCE-REGISTRY). When
	// set, the 3 shared-resource checks read the env's infra graph (ICG)
	// instead of manifests marked platform-owned — a marking that exists
	// nowhere and that platform resources (Secret Manager, Parameter Manager,
	// bucket, topic) could not carry anyway. nil = the checks report skip.
	SharedResourceFactory func(workspace string) SharedResourceSource

	// SecretSourceFactory is optional (CD-DEPLOY-PASS-SECRETS-VAULT). When
	// set, deploy.preflight checks that every secret referenced by the
	// manifest has a declared source (path in the human vault) in the
	// requesting workspace's registry. nil = check reports skip.
	SecretSourceFactory func(workspace string) SecretSourceCatalog

	// ParamReferenceFactory is optional (CD-DEPLOY-MANIFEST-PARAM-GOVERNANCE-GATE).
	// When set, deploy.preflight checks that every ParamRef referenced by the
	// manifest has a declared reference in the requesting workspace's registry,
	// AND that the declared reference matches the manifest's Reference for
	// that key — closing the gap where add-param's write-time gate only
	// checks Key governance exists, never that Reference matches what was
	// authorised. nil = check reports skip.
	ParamReferenceFactory func(workspace string) ParamReferenceCatalog

	// WorkspaceExistence is optional (Decision D, 2026-08-29). When set,
	// deploy.manifest-set-write-delegation validates delegate_workspace_id
	// against it before granting delegated write access. nil skips the check
	// (tests) — production wiring always sets it (see cmd/ukar-core).
	WorkspaceExistence WorkspaceExistence
}

// PreflightGateRecorder records the deploy.preflight outcome as the canonical
// `preflight` gate on a pipeline (fail→failed/Blocks, ok→passed).
type PreflightGateRecorder interface {
	RecordPreflight(ctx context.Context, pipelineID string, ok bool, evidence string) (deploy.Gate, error)
}

// DeployHandlers dispatches POST /tools/deploy.* requests.
type DeployHandlers struct{ d DeployDeps }

// NewDeployHandlers constructs DeployHandlers from its dependencies.
func NewDeployHandlers(d DeployDeps) *DeployHandlers { return &DeployHandlers{d: d} }

// Request-scoping helpers (manifest, iacConfig, reverseEngineer,
// requestorAndScope) live in scoping.go.

// ---------------------------------------------------------------------------
// Error mapping
// ---------------------------------------------------------------------------

// deployErr maps deploy domain sentinels to HTTP status codes. Validation
// violations, unavailable-adapter, and provider-read (cloud CLI auth/reauth)
// failures are 422 — so their actionable detail crosses the wire instead of
// being masked as a generic 500; not-found is 404; unknown errors are 500.
func deployErr(err error) int {
	switch {
	case errors.Is(err, errForbidden), errors.Is(err, shared.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, deploy.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, deploy.ErrManifestInvalid),
		errors.Is(err, deploy.ErrInvalidTransition),
		errors.Is(err, deploy.ErrInvalidEnv),
		errors.Is(err, deploy.ErrEmptyService),
		errors.Is(err, shared.ErrOwnerRequired),
		errors.Is(err, shared.ErrPlatformOwnerMismatch),
		errors.Is(err, depapp.ErrGateBlocked),
		errors.Is(err, deploy.ErrReconcilerUnavailable),
		errors.Is(err, deploy.ErrCompiledRunbookInvalid),
		errors.Is(err, depapp.ErrUnsupportedWorkload),
		errors.Is(err, depapp.ErrUnrenderable),
		errors.Is(err, deploy.ErrProviderReadFailed):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

// ---------------------------------------------------------------------------
// Register
// ---------------------------------------------------------------------------

// Register attaches every deploy tool endpoint to mux.
func (h *DeployHandlers) Register(mux *http.ServeMux) {
	h.registerManifestRoutes(mux)
	// Pipeline.
	mux.HandleFunc("POST /tools/deploy.pipeline-init", h.handlePipelineInit)
	mux.HandleFunc("POST /tools/deploy.pipeline-promote", h.handlePipelinePromote)
	mux.HandleFunc("POST /tools/deploy.pipeline-rollback", h.handlePipelineRollback)
	mux.HandleFunc("POST /tools/deploy.pipeline-retry", h.handlePipelineRetry)
	mux.HandleFunc("POST /tools/deploy.pipeline-status", h.handlePipelineStatus)
	mux.HandleFunc("POST /tools/deploy.pipeline-history", h.handlePipelineHistory)
	// Gate.
	mux.HandleFunc("POST /tools/deploy.gate-open", h.handleGateOpen)
	mux.HandleFunc("POST /tools/deploy.gate-pass", h.handleGatePass)
	mux.HandleFunc("POST /tools/deploy.gate-fail", h.handleGateFail)
	mux.HandleFunc("POST /tools/deploy.gate-skip", h.handleGateSkip)
	mux.HandleFunc("POST /tools/deploy.gate-list", h.handleGateList)
	mux.HandleFunc("POST /tools/deploy.gate-blocking", h.handleGateBlocking)
	// Reconcile.
	mux.HandleFunc("POST /tools/deploy.reconcile", h.handleReconcile)
	// Generation.
	mux.HandleFunc("POST /tools/deploy.generate-manifest", h.handleGenerateManifest)
	mux.HandleFunc("POST /tools/deploy.generate-pipeline", h.handleGeneratePipeline)
	// Viz.
	mux.HandleFunc("POST /tools/deploy.viz-pipeline-topology", h.handleVizPipelineTopology)
	mux.HandleFunc("POST /tools/deploy.viz-gate-dashboard", h.handleVizGateDashboard)
	// Shell generation.
	mux.HandleFunc("POST /tools/deploy.shell-generate", h.handleShellGenerate)
	// Graph validation.
	mux.HandleFunc("POST /tools/deploy.graph-validate", h.handleGraphValidate)
	// Pre-deploy safety preflight.
	mux.HandleFunc("POST /tools/deploy.preflight", h.handlePreflight)
	// Log observability.
	mux.HandleFunc("POST /tools/deploy.log-list", h.handleLogList)
	mux.HandleFunc("POST /tools/deploy.log-parse", h.handleLogParse)
	mux.HandleFunc("POST /tools/deploy.log-assess", h.handleLogAssess)
	// Migration scan.
	mux.HandleFunc("POST /tools/deploy.migrate-scan", h.handleMigrateScan)
	// Env-var scan.
	mux.HandleFunc("POST /tools/deploy.manifest-env-var-scan", h.handleManifestEnvVarScan)
	// Manifest extras (medium).
	mux.HandleFunc("POST /tools/deploy.manifest-group-list", h.handleManifestGroupList)
	mux.HandleFunc("POST /tools/deploy.manifest-group-show", h.handleManifestGroupShow)
	mux.HandleFunc("POST /tools/deploy.manifest-sync", h.handleManifestSync)
	mux.HandleFunc("POST /tools/deploy.manifest-target-set", h.handleManifestTargetSet)
	mux.HandleFunc("POST /tools/deploy.param-ingest", h.handleParamIngest)
	mux.HandleFunc("POST /tools/deploy.infra-verify", h.handleInfraVerify)
}

// ---------------------------------------------------------------------------
// Shared request/response types
// ---------------------------------------------------------------------------

// deployServiceEnvReq is reused across endpoints that identify a manifest by
// service name + environment.
type deployServiceEnvReq struct {
	Service string `json:"service"`
	Env     string `json:"env"`
}

// deployIDReq is used by pipeline endpoints that only need a pipeline ID.
type deployIDReq struct {
	ID string `json:"id"`
}

// renderedResp wraps a deterministic text rendering of a manifest.
type renderedResp struct {
	Rendered string `json:"rendered"`
}

// mermaidResp wraps a Mermaid diagram string.
type mermaidResp struct {
	Mermaid string `json:"mermaid"`
}

// ---------------------------------------------------------------------------
// Pipeline handlers live in pipeline_handlers.go (same package).
// ---------------------------------------------------------------------------
// Gate request types + handlers
// ---------------------------------------------------------------------------

type gateOpenReq struct {
	PipelineID string `json:"pipeline_id"`
	Stage      string `json:"stage"`
	Name       string `json:"name"`
}

type gateResolveReq struct {
	PipelineID string `json:"pipeline_id"`
	Stage      string `json:"stage"`
	Name       string `json:"name"`
	Evidence   string `json:"evidence"`
}

type gatePipelineReq struct {
	PipelineID string `json:"pipeline_id"`
}

func (h *DeployHandlers) handleGateOpen(w http.ResponseWriter, r *http.Request) {
	var req gateOpenReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.PipelineID == "" || req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "pipeline_id and name are required")
		return
	}
	g, err := h.d.Gate.Open(r.Context(), req.PipelineID, deploy.Stage(req.Stage), req.Name)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, g)
}

func (h *DeployHandlers) handleGatePass(w http.ResponseWriter, r *http.Request) {
	h.resolveGate(w, r, h.d.Gate.Pass)
}

func (h *DeployHandlers) handleGateFail(w http.ResponseWriter, r *http.Request) {
	h.resolveGate(w, r, h.d.Gate.Fail)
}

func (h *DeployHandlers) handleGateSkip(w http.ResponseWriter, r *http.Request) {
	h.resolveGate(w, r, h.d.Gate.Skip)
}

// resolveGate decodes a gateResolveReq and calls fn (Pass, Fail, or Skip).
func (h *DeployHandlers) resolveGate(w http.ResponseWriter, r *http.Request,
	fn func(context.Context, string, deploy.Stage, string, string) (deploy.Gate, error)) {
	var req gateResolveReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.PipelineID == "" || req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "pipeline_id and name are required")
		return
	}
	g, err := fn(r.Context(), req.PipelineID, deploy.Stage(req.Stage), req.Name, req.Evidence)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, g)
}

func (h *DeployHandlers) handleGateList(w http.ResponseWriter, r *http.Request) {
	var req gatePipelineReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.PipelineID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "pipeline_id is required")
		return
	}
	gates, err := h.d.Gate.List(r.Context(), req.PipelineID)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, gates)
}

func (h *DeployHandlers) handleGateBlocking(w http.ResponseWriter, r *http.Request) {
	var req gatePipelineReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.PipelineID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "pipeline_id is required")
		return
	}
	gates, err := h.d.Gate.Blocking(r.Context(), req.PipelineID)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, gates)
}

// ---------------------------------------------------------------------------
// Reconcile handler
// ---------------------------------------------------------------------------

func (h *DeployHandlers) handleReconcile(w http.ResponseWriter, r *http.Request) {
	var req deployServiceEnvReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Service == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service is required")
		return
	}
	result, err := h.d.Reconcile.Reconcile(r.Context(), req.Service, deploy.Env(req.Env))
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// ---------------------------------------------------------------------------
// Generation handlers (return {"rendered":"..."})
// ---------------------------------------------------------------------------

func (h *DeployHandlers) handleGenerateManifest(w http.ResponseWriter, r *http.Request) {
	var req deployServiceEnvReq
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
	httputil.WriteJSON(w, http.StatusOK, renderedResp{Rendered: h.d.Gen.RenderManifest(m)})
}

func (h *DeployHandlers) handleGeneratePipeline(w http.ResponseWriter, r *http.Request) {
	var req deployServiceEnvReq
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
	httputil.WriteJSON(w, http.StatusOK, renderedResp{Rendered: h.d.Gen.RenderPipelineSkeleton(m)})
}

// ---------------------------------------------------------------------------
// Viz handlers (return {"mermaid":"..."})
// ---------------------------------------------------------------------------

func (h *DeployHandlers) handleVizPipelineTopology(w http.ResponseWriter, r *http.Request) {
	var req deployIDReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	p, err := h.d.Pipeline.Status(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, mermaidResp{Mermaid: h.d.Viz.PipelineTopology(p)})
}

func (h *DeployHandlers) handleVizGateDashboard(w http.ResponseWriter, r *http.Request) {
	var req gatePipelineReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.PipelineID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "pipeline_id is required")
		return
	}
	gates, err := h.d.Gate.List(r.Context(), req.PipelineID)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, mermaidResp{Mermaid: h.d.Viz.GateDashboard(gates)})
}