package iachttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

// invalidEnvErrMsg is derived from shared.WellKnownEnvs so it stays in sync
// automatically when new canonical envs are added. Custom/sandbox envs are
// also accepted — this message is a hint, not an exhaustive list.
var invalidEnvErrMsg = func() string {
	parts := make([]string, len(shared.WellKnownEnvs))
	for i, e := range shared.WellKnownEnvs {
		parts[i] = string(e)
	}
	return "env is required; well-known values: " + strings.Join(parts, ", ") + " (custom envs also accepted)"
}()

// ---------------------------------------------------------------------------
// Local service interfaces — tests inject fakes; concrete *iacapp.* services
// satisfy them structurally.
// ---------------------------------------------------------------------------

// IaCConfigSvc is the config use-case surface used by the HTTP layer.
type IaCConfigSvc interface {
	Upsert(ctx context.Context, name string, env iac.ConfigEnv, value string, secret bool, description, owner, justification string) error
	List(ctx context.Context, env iac.ConfigEnv) ([]iac.ConfigKey, error)
	Matrix(ctx context.Context, envs []iac.ConfigEnv) (iac.ConfigMatrix, error)
	ParityCheck(ctx context.Context, envs []iac.ConfigEnv) ([]iac.ParityResult, error)
	Promote(ctx context.Context, name string, from, to iac.ConfigEnv) error
	Preflight(ctx context.Context, env iac.ConfigEnv) ([]string, error)
}

// SeedStatus classifies the outcome of a single seed attempt.
type SeedStatus string

const (
	SeedCreated       SeedStatus = "created"
	SeedAlreadyExists SeedStatus = "already_exists"
	SeedWouldCreate   SeedStatus = "would_create"
	SeedError         SeedStatus = "error"
)

// SeedResult is the per-resource outcome of a seed operation.
type SeedResult struct {
	Name   string     `json:"name"`
	Status SeedStatus `json:"status"`
	Error  string     `json:"error,omitempty"`
}

// IaCSecretSeeder seeds GCP Secret Manager from a list of config key names.
type IaCSecretSeeder interface {
	SeedSecrets(ctx context.Context, names []string, dryRun bool) ([]SeedResult, error)
}

// IaCParamSeeder seeds GCP Parameter Manager from a list of config key names+values.
type IaCParamSeeder interface {
	SeedParams(ctx context.Context, pairs []NameValue, dryRun bool) ([]SeedResult, error)
}

// NameValue is a name+value pair for parameter seeding.
type NameValue struct{ Name, Value string }

// IaCDomainSvc is the domain lifecycle surface.
type IaCDomainSvc interface {
	Init(ctx context.Context, name string, dependsOn []string, resources []iac.Resource, description, owner, justification string) (iac.IaCDomain, error)
	List(ctx context.Context) ([]iac.IaCDomain, error)
	Get(ctx context.Context, name string) (iac.IaCDomain, error)
	Plan(ctx context.Context, name string, desired iac.IaCDomain) (iac.Plan, error)
	DependencyOrder(ctx context.Context) ([]string, error)
}

// IaCDriftSvc is the drift detection surface.
type IaCDriftSvc interface {
	Detect(ctx context.Context, name string) (iac.DriftReport, error)
	Latest(ctx context.Context, name string) (iac.DriftReport, error)
}

// IaCApplySvc is the apply/fail lifecycle surface.
type IaCApplySvc interface {
	Apply(ctx context.Context, name string) error
	MarkDrifted(ctx context.Context, name string) error
	Fail(ctx context.Context, name string) error
}

// IaCVizSvc is the Mermaid diagram generation surface. Methods are pure
// (no context, no error) — values are fetched by the handlers and passed in.
type IaCVizSvc interface {
	Topology(domains []iac.IaCDomain) string
	ConfigGraph(matrix iac.ConfigMatrix, envs []iac.ConfigEnv) string
	ParityMatrix(results []iac.ParityResult, envs []iac.ConfigEnv) string
	DriftDashboard(report iac.DriftReport) string
}

// ---------------------------------------------------------------------------
// IaCDeps / IaCHandlers
// ---------------------------------------------------------------------------

// IaCDeps bundles every dependency IaCHandlers needs.
// Config/Domain/Drift/Apply are per-request factories keyed by workspace ID
// (EP-066 W3 / CD-709). Viz is pure (stateless) and shared across workspaces.
// bootWorkspaceID is the fallback used when X-Ukar-Workspace is absent.
type IaCDeps struct {
	ConfigFactory func(ws string) IaCConfigSvc
	DomainFactory func(ws string) IaCDomainSvc
	DriftFactory  func(ws string) IaCDriftSvc
	ApplyFactory  func(ws string) IaCApplySvc
	Viz           IaCVizSvc
	// CatalogFactory is optional. When set, iac.config-upsert dual-writes to
	// iac_catalog when catalog context fields (description, owner, justification)
	// are provided in the request body.
	CatalogFactory func(ws string) CatalogSvc
	// BootWorkspaceID is the workspace resolved at server boot (UKAR_WORKSPACE_ID
	// env var or explicit flag). Used as fallback when no X-Ukar-Workspace header
	// is present, mirroring the KanbanDeps.WorkspaceID pattern.
	BootWorkspaceID string
	// SecretSeederFactory returns a seeder for the given GCP project.
	// Optional: when nil, iac.secret-seed returns 503.
	SecretSeederFactory func(project string) IaCSecretSeeder
	// ParamSeederFactory returns a seeder for the given GCP project.
	// Optional: when nil, iac.param-seed returns 503.
	ParamSeederFactory func(project string) IaCParamSeeder
}

// IaCHandlers dispatches POST /tools/iac.* requests.
type IaCHandlers struct{ d IaCDeps }

// NewIaCHandlers constructs IaCHandlers from its dependencies.
func NewIaCHandlers(d IaCDeps) *IaCHandlers { return &IaCHandlers{d: d} }

// effectiveWS returns the workspace for this request: X-Ukar-Workspace header
// (injected by MCP proxy from session cwd, CD-689) when present, else boot default.
func (h *IaCHandlers) effectiveWS(r *http.Request) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	return h.d.BootWorkspaceID
}

func (h *IaCHandlers) configSvc(r *http.Request) IaCConfigSvc { return h.d.ConfigFactory(h.effectiveWS(r)) }
func (h *IaCHandlers) domainSvc(r *http.Request) IaCDomainSvc { return h.d.DomainFactory(h.effectiveWS(r)) }
func (h *IaCHandlers) driftSvc(r *http.Request) IaCDriftSvc   { return h.d.DriftFactory(h.effectiveWS(r)) }
func (h *IaCHandlers) applySvc(r *http.Request) IaCApplySvc   { return h.d.ApplyFactory(h.effectiveWS(r)) }

// catalogSvc returns a CatalogSvc for the effective workspace, or nil if CatalogFactory is not wired.
func (h *IaCHandlers) catalogSvc(r *http.Request) CatalogSvc {
	if h.d.CatalogFactory == nil {
		return nil
	}
	return h.d.CatalogFactory(h.effectiveWS(r))
}

// Register attaches every iac tool endpoint to mux.
func (h *IaCHandlers) Register(mux *http.ServeMux) {
	// Config
	mux.HandleFunc("POST /tools/iac.config-manage", h.handleConfigManage)
	mux.HandleFunc("POST /tools/iac.config-upsert", h.handleConfigUpsert)
	mux.HandleFunc("POST /tools/iac.config-matrix", h.handleConfigMatrix)
	mux.HandleFunc("POST /tools/iac.config-parity", h.handleConfigParity)
	mux.HandleFunc("POST /tools/iac.config-promote", h.handleConfigPromote)
	mux.HandleFunc("POST /tools/iac.config-preflight", h.handleConfigPreflight)
	// Domain
	mux.HandleFunc("POST /tools/iac.domain-init", h.handleDomainInit)
	mux.HandleFunc("POST /tools/iac.domain-list", h.handleDomainList)
	mux.HandleFunc("POST /tools/iac.domain-get", h.handleDomainGet)
	mux.HandleFunc("POST /tools/iac.domain-plan", h.handleDomainPlan)
	mux.HandleFunc("POST /tools/iac.domain-dependency-order", h.handleDomainDependencyOrder)
	// Drift
	mux.HandleFunc("POST /tools/iac.drift-detect", h.handleDriftDetect)
	mux.HandleFunc("POST /tools/iac.drift-latest", h.handleDriftLatest)
	// Apply
	mux.HandleFunc("POST /tools/iac.apply", h.handleApply)
	mux.HandleFunc("POST /tools/iac.mark-drifted", h.handleMarkDrifted)
	mux.HandleFunc("POST /tools/iac.fail", h.handleFail)
	// Viz — handlers fetch live data then render Mermaid
	mux.HandleFunc("POST /tools/iac.viz-topology", h.handleVizTopology)
	mux.HandleFunc("POST /tools/iac.viz-config-graph", h.handleVizConfigGraph)
	mux.HandleFunc("POST /tools/iac.viz-parity-matrix", h.handleVizParityMatrix)
	mux.HandleFunc("POST /tools/iac.viz-drift-dashboard", h.handleVizDriftDashboard)
	// State bootstrap.
	mux.HandleFunc("POST /tools/iac.state-bootstrap", h.handleStateBootstrap)
	// Guard audits.
	mux.HandleFunc("POST /tools/iac.fence-audit", h.handleFenceAudit)
	mux.HandleFunc("POST /tools/iac.mutable-fields-audit", h.handleMutableFieldsAudit)
	// ADO pipeline generation.
	mux.HandleFunc("POST /tools/iac.pipeline-generate-ado", h.handlePipelineGenerateADO)
	// Extra viz.
	mux.HandleFunc("POST /tools/iac.viz-consumer-map", h.handleVizConsumerMap)
	mux.HandleFunc("POST /tools/iac.viz-publish-all", h.handleVizPublishAll)
	// Config schema governance.
	mux.HandleFunc("POST /tools/iac.config-schema-init", h.handleConfigSchemaInit)
	mux.HandleFunc("POST /tools/iac.config-schema-sync", h.handleConfigSchemaSync)
	mux.HandleFunc("POST /tools/iac.config-dependency-map", h.handleConfigDependencyMap)
	// Workspace CRUD.
	mux.HandleFunc("POST /tools/iac.workspace-new", h.handleWorkspaceNew)
	mux.HandleFunc("POST /tools/iac.workspace-list", h.handleWorkspaceList)
	mux.HandleFunc("POST /tools/iac.workspace-select", h.handleWorkspaceSelect)
	mux.HandleFunc("POST /tools/iac.workspace-delete", h.handleWorkspaceDelete)
	// GCP provisioning seed.
	mux.HandleFunc("POST /tools/iac.secret-seed", h.handleSecretSeed)
	mux.HandleFunc("POST /tools/iac.param-seed", h.handleParamSeed)
}

// ---------------------------------------------------------------------------
// Error mapping
// ---------------------------------------------------------------------------

// iacErr maps iac domain sentinels to HTTP status codes.
// ErrNotFound → 404; validation/state/infra sentinels → 422; unknown → 500.
func iacErr(err error) int {
	switch {
	case errors.Is(err, iac.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, iac.ErrEmptyName),
		errors.Is(err, iac.ErrInvalidEnv),
		errors.Is(err, iac.ErrMissingContext),
		errors.Is(err, iac.ErrParityViolation),
		errors.Is(err, iac.ErrDriftDetected),
		errors.Is(err, iac.ErrDomainCycle),
		errors.Is(err, iac.ErrInvalidTransition),
		errors.Is(err, iac.ErrInspectorUnavailable):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

// ---------------------------------------------------------------------------
// Request / response types
// ---------------------------------------------------------------------------

type iacConfigUpsertReq struct {
	Name   string `json:"name"`
	Env    string `json:"env"`
	Value  string `json:"value"`
	Secret bool   `json:"secret"`
}

type iacEnvsReq struct {
	Envs []iac.ConfigEnv `json:"envs"`
}

type iacConfigPromoteReq struct {
	Name string `json:"name"`
	From string `json:"from"`
	To   string `json:"to"`
}

type iacEnvReq struct {
	Env string `json:"env"`
}

type iacDomainInitReq struct {
	Name          string         `json:"name"`
	DependsOn     []string       `json:"depends_on"`
	Resources     []iac.Resource `json:"resources"`
	Description   string         `json:"description"`
	Owner         string         `json:"owner"`
	Justification string         `json:"justification"`
}

type iacDomainPlanReq struct {
	Name    string        `json:"name"`
	Desired iac.IaCDomain `json:"desired"`
}

type iacNameReq struct {
	Name string `json:"name"`
}

type iacMermaidResp struct {
	Mermaid string `json:"mermaid"`
}

// ---------------------------------------------------------------------------
// Config handlers
// ---------------------------------------------------------------------------

func (h *IaCHandlers) handleConfigUpsert(w http.ResponseWriter, r *http.Request) {
	var req iacConfigUpsertReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	const legacySentinel = "via:iac.config-upsert(deprecated)"
	if err := h.configSvc(r).Upsert(r.Context(), req.Name, iac.ConfigEnv(req.Env), req.Value, req.Secret, legacySentinel, legacySentinel, legacySentinel); err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true,
		"_deprecated": map[string]string{"migrate_to": "iac.config-manage", "action": "upsert"}})
}

func (h *IaCHandlers) handleConfigMatrix(w http.ResponseWriter, r *http.Request) {
	var req iacEnvsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	matrix, err := h.configSvc(r).Matrix(r.Context(), req.Envs)
	if err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, maskConfigMatrix(matrix))
}

// maskConfigMatrix returns a copy of the matrix with every secret key's value
// masked via iac.ConfigKey.Masked(). The read boundary MUST never serialise a
// secret's plaintext value; the masking rule lives in the domain so all
// adapters share one definition.
func maskConfigMatrix(m iac.ConfigMatrix) iac.ConfigMatrix {
	out := make(iac.ConfigMatrix, len(m))
	for name, byEnv := range m {
		masked := make(map[iac.ConfigEnv]iac.ConfigKey, len(byEnv))
		for env, key := range byEnv {
			masked[env] = key.Masked()
		}
		out[name] = masked
	}
	return out
}

func (h *IaCHandlers) handleConfigParity(w http.ResponseWriter, r *http.Request) {
	var req iacEnvsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	results, err := h.configSvc(r).ParityCheck(r.Context(), req.Envs)
	if err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"results": results,
		"_deprecated": map[string]string{"migrate_to": "iac.config-manage", "action": "parity"}})
}

func (h *IaCHandlers) handleConfigPromote(w http.ResponseWriter, r *http.Request) {
	var req iacConfigPromoteReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if err := h.configSvc(r).Promote(r.Context(), req.Name, iac.ConfigEnv(req.From), iac.ConfigEnv(req.To)); err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true,
		"_deprecated": map[string]string{"migrate_to": "iac.config-manage", "action": "promote"}})
}

func (h *IaCHandlers) handleConfigPreflight(w http.ResponseWriter, r *http.Request) {
	var req iacEnvReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	problems, err := h.configSvc(r).Preflight(r.Context(), iac.ConfigEnv(req.Env))
	if err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"problems": problems,
		"_deprecated": map[string]string{"migrate_to": "iac.config-manage", "action": "preflight"}})
}

// ---------------------------------------------------------------------------
// Domain handlers
// ---------------------------------------------------------------------------

func (h *IaCHandlers) handleDomainInit(w http.ResponseWriter, r *http.Request) {
	var req iacDomainInitReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	d, err := h.domainSvc(r).Init(r.Context(), req.Name, req.DependsOn, req.Resources,
		req.Description, req.Owner, req.Justification)
	if err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	// Slim mutating-create response: {ack:true, name}. Detail available via iac.domain-get.
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true, "name": d.Name})
}

// iacDomainStub is the slim domain stub returned by iac.domain-list.
// Use iac.domain-get for the full domain (resources, depends_on).
type iacDomainStub struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

func (h *IaCHandlers) handleDomainList(w http.ResponseWriter, r *http.Request) {
	domains, err := h.domainSvc(r).List(r.Context())
	if err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	stubs := make([]iacDomainStub, len(domains))
	for i, d := range domains {
		stubs[i] = iacDomainStub{Name: d.Name, Status: string(d.Status)}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"count": len(stubs), "items": stubs})
}

func (h *IaCHandlers) handleDomainGet(w http.ResponseWriter, r *http.Request) {
	var req iacNameReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	d, err := h.domainSvc(r).Get(r.Context(), req.Name)
	if err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, d)
}

func (h *IaCHandlers) handleDomainPlan(w http.ResponseWriter, r *http.Request) {
	var req iacDomainPlanReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	plan, err := h.domainSvc(r).Plan(r.Context(), req.Name, req.Desired)
	if err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, plan)
}

func (h *IaCHandlers) handleDomainDependencyOrder(w http.ResponseWriter, r *http.Request) {
	order, err := h.domainSvc(r).DependencyOrder(r.Context())
	if err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string][]string{"order": order})
}

// ---------------------------------------------------------------------------
// Drift handlers
// ---------------------------------------------------------------------------

func (h *IaCHandlers) handleDriftDetect(w http.ResponseWriter, r *http.Request) {
	var req iacNameReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	report, err := h.driftSvc(r).Detect(r.Context(), req.Name)
	if err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, report)
}

func (h *IaCHandlers) handleDriftLatest(w http.ResponseWriter, r *http.Request) {
	var req iacNameReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	report, err := h.driftSvc(r).Latest(r.Context(), req.Name)
	if err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, report)
}

// ---------------------------------------------------------------------------
// Apply handlers
// ---------------------------------------------------------------------------

func (h *IaCHandlers) handleApply(w http.ResponseWriter, r *http.Request) {
	var req iacNameReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if err := h.applySvc(r).Apply(r.Context(), req.Name); err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true})

}

func (h *IaCHandlers) handleMarkDrifted(w http.ResponseWriter, r *http.Request) {
	var req iacNameReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if err := h.applySvc(r).MarkDrifted(r.Context(), req.Name); err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true})
}

func (h *IaCHandlers) handleFail(w http.ResponseWriter, r *http.Request) {
	var req iacNameReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if err := h.applySvc(r).Fail(r.Context(), req.Name); err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"ack": true})
}

// Viz handlers — fetch live data then render Mermaid.

func (h *IaCHandlers) handleVizTopology(w http.ResponseWriter, r *http.Request) {
	domains, err := h.domainSvc(r).List(r.Context())
	if err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, iacMermaidResp{Mermaid: h.d.Viz.Topology(domains)})
}

func (h *IaCHandlers) handleVizConfigGraph(w http.ResponseWriter, r *http.Request) {
	var req iacEnvsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	matrix, err := h.configSvc(r).Matrix(r.Context(), req.Envs)
	if err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, iacMermaidResp{Mermaid: h.d.Viz.ConfigGraph(matrix, req.Envs)})
}

func (h *IaCHandlers) handleVizParityMatrix(w http.ResponseWriter, r *http.Request) {
	var req iacEnvsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	results, err := h.configSvc(r).ParityCheck(r.Context(), req.Envs)
	if err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, iacMermaidResp{Mermaid: h.d.Viz.ParityMatrix(results, req.Envs)})
}

func (h *IaCHandlers) handleVizDriftDashboard(w http.ResponseWriter, r *http.Request) {
	var req iacNameReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	report, err := h.driftSvc(r).Latest(r.Context(), req.Name)
	if err != nil {
		httputil.WriteError(w, iacErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, iacMermaidResp{Mermaid: h.d.Viz.DriftDashboard(report)})
}
