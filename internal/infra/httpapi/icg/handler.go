package icghttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ICGHandlers dispatches POST /tools/icg.* requests.
type ICGHandlers struct {
	svc    ICGSvc
	bootWS string
	// deriveFactory é opcional (CD-SHARED-RESOURCE-REGISTRY): popula o grafo
	// a partir dos manifests do workspace. Ver handler_derive_consumers.go.
	deriveFactory func(workspace string) ConsumerDeriver
}

func NewICGHandlers(svc ICGSvc, bootWS string) *ICGHandlers {
	return &ICGHandlers{svc: svc, bootWS: bootWS}
}

func (h *ICGHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/icg.type-register", h.handleTypeRegister)
	mux.HandleFunc("POST /tools/icg.type-list", h.handleTypeList)
	mux.HandleFunc("POST /tools/icg.relation-register", h.handleRelationRegister)
	mux.HandleFunc("POST /tools/icg.relation-list", h.handleRelationList)
	mux.HandleFunc("POST /tools/icg.entity-register", h.handleEntityRegister)
	mux.HandleFunc("POST /tools/icg.entity-get", h.handleEntityGet)
	mux.HandleFunc("POST /tools/icg.entity-update", h.handleEntityUpdate)
	mux.HandleFunc("POST /tools/icg.entity-list", h.handleEntityList)
	mux.HandleFunc("POST /tools/icg.entity-delete", h.handleEntityDelete)
	mux.HandleFunc("POST /tools/icg.entity-retype", h.handleEntityRetype)
	// EP-ICG-LIVE-CMDB: pull live cloud config into Metadata["_observed"]
	mux.HandleFunc("POST /tools/icg.entity-refresh-status", h.handleEntityRefreshStatus)
	mux.HandleFunc("POST /tools/icg.edge-link", h.handleEdgeLink)
	mux.HandleFunc("POST /tools/icg.edge-unlink", h.handleEdgeUnlink)
	mux.HandleFunc("POST /tools/icg.graph-view", h.handleGraphView)
	// CD-SHARED-RESOURCE-REGISTRY: popula o grafo a partir dos manifests
	mux.HandleFunc("POST /tools/icg.derive-consumers", h.handleDeriveConsumers)
	mux.HandleFunc("POST /tools/icg.gate-check", h.handleGateCheck)
	// W2-1: policy storage
	mux.HandleFunc("POST /tools/icg.policy-add", h.handlePolicyAdd)
	mux.HandleFunc("POST /tools/icg.policy-list", h.handlePolicyList)
	mux.HandleFunc("POST /tools/icg.policy-deactivate", h.handlePolicyDeactivate)
	// W2-2/W2-3: compliance evaluation + reporting + diff
	mux.HandleFunc("POST /tools/icg.compliance-eval", h.handleComplianceEval)
	mux.HandleFunc("POST /tools/icg.compliance-report", h.handleComplianceReport)
	mux.HandleFunc("POST /tools/icg.diff", h.handleGraphDiff)
	// W3-1: scheduled assessment
	mux.HandleFunc("POST /tools/icg.assess-schedule", h.handleAssessSchedule)
	mux.HandleFunc("POST /tools/icg.assess-status", h.handleAssessStatus)
	// W3-3: gate listing + IBOM integration
	mux.HandleFunc("POST /tools/icg.gate-list", h.handleGateList)
	// W0 (EP-112): discovery import from Terraform state / GCP CAI
	mux.HandleFunc("POST /tools/icg.import-from-state", h.handleImportFromState)
	// W3 (EP-112): live discovery from a cloud provider
	mux.HandleFunc("POST /tools/icg.discover", h.handleDiscover)
	// EP-113: change history reads
	mux.HandleFunc("POST /tools/icg.entity-history", h.handleEntityHistory)
	mux.HandleFunc("POST /tools/icg.edge-history", h.handleEdgeHistory)
	// EP-112 W7: lifecycle wizard decision engine
	mux.HandleFunc("POST /tools/icg.lifecycle-next", h.handleLifecycleNext)
	mux.HandleFunc("POST /tools/icg.resolve-config", h.handleResolveConfig)

	mux.HandleFunc("POST /tools/icg.env-workspace-link", h.handleEnvWorkspaceLink)
	mux.HandleFunc("POST /tools/icg.snapshot-export", h.handleSnapshotExport)
	mux.HandleFunc("POST /tools/icg.snapshot-restore", h.handleSnapshotRestore)
}

func (h *ICGHandlers) sessionID(r *http.Request) string {
	return r.Header.Get("X-Ukar-Session-ID")
}

// resolveWS resolves the workspace for a request (CD-ICG-WORKSPACE-ID-
// MANDATORY): bodyWS (the JSON body's workspace_id field) wins over the
// X-Ukar-Workspace header. Deliberately never falls back to bootWS — the
// card's own acceptance criteria say so explicitly ("create sem
// workspace_id explícito falha com erro claro (fail-closed), nunca default
// pro workspace de boot"): an ambiguous request must reach the service
// layer's icg.ErrInvalidWorkspaceID (→ 400), not silently write into
// whatever workspace ukar-core happened to boot in. bootWS is accepted by
// every constructor for call-site symmetry but is intentionally unused here.
func (h *ICGHandlers) resolveWS(r *http.Request, bodyWS string) string {
	return resolveWorkspace(r, bodyWS, h.bootWS)
}

// resolveWorkspace is the free-function form of resolveWS, shared by every
// icghttp sub-handlers struct (ICGTemplateHandlers, ICGCodegenHandlers, …)
// that isn't *ICGHandlers itself but still needs the same precedence rule.
// bootWS is intentionally never returned — see resolveWS's doc comment.
func resolveWorkspace(r *http.Request, bodyWS, _ string) string {
	if bodyWS != "" {
		return bodyWS
	}
	return r.Header.Get("X-Ukar-Workspace")
}

// ─── icg.type-register ────────────────────────────────────────────────────────

type typeRegisterReq struct {
	ID             string          `json:"id"`
	Label          string          `json:"label"`
	ParentTypes    []string        `json:"parent_types"`
	MetadataSchema json.RawMessage `json:"metadata_schema"`
}

func (h *ICGHandlers) handleTypeRegister(w http.ResponseWriter, r *http.Request) {
	var req typeRegisterReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Label == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and label are required")
		return
	}
	t := icg.EntityType{
		ID: req.ID, Label: req.Label,
		ParentTypes: req.ParentTypes, MetadataSchema: req.MetadataSchema,
		CreatedAt: time.Now(),
	}
	if err := h.svc.RegisterEntityType(r.Context(), t); err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"ack": true, "id": req.ID})
}

// ─── icg.type-list ────────────────────────────────────────────────────────────

func (h *ICGHandlers) handleTypeList(w http.ResponseWriter, r *http.Request) {
	types, err := h.svc.ListEntityTypes(r.Context())
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	if types == nil {
		types = []icg.EntityType{}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"entity_types": types})
}

// ─── icg.relation-register ───────────────────────────────────────────────────

type relationRegisterReq struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	FromTypes   []string `json:"from_types"`
	ToTypes     []string `json:"to_types"`
	Cardinality string   `json:"cardinality"`
}

func (h *ICGHandlers) handleRelationRegister(w http.ResponseWriter, r *http.Request) {
	var req relationRegisterReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.Label == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and label are required")
		return
	}
	t := icg.RelationType{
		ID: req.ID, Label: req.Label,
		FromTypes: req.FromTypes, ToTypes: req.ToTypes,
		Cardinality: req.Cardinality, CreatedAt: time.Now(),
	}
	if err := h.svc.RegisterRelationType(r.Context(), t); err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{"ack": true, "id": req.ID})
}

// ─── icg.relation-list ────────────────────────────────────────────────────────

func (h *ICGHandlers) handleRelationList(w http.ResponseWriter, r *http.Request) {
	types, err := h.svc.ListRelationTypes(r.Context())
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	if types == nil {
		types = []icg.RelationType{}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"relation_types": types})
}

// ─── icg.entity-register ──────────────────────────────────────────────────────

type entityRegisterReq struct {
	ID          string          `json:"id"`
	TypeID      string          `json:"type_id"`
	Env         string          `json:"env"`
	Name        string          `json:"name"`
	ParentID    string          `json:"parent_id"`
	Metadata    json.RawMessage `json:"metadata"`
	WorkspaceID string          `json:"workspace_id"`
}

func (h *ICGHandlers) handleEntityRegister(w http.ResponseWriter, r *http.Request) {
	var req entityRegisterReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.TypeID == "" || req.Env == "" || req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id, type_id, env, name are required")
		return
	}
	e := icg.Entity{
		ID: req.ID, TypeID: req.TypeID, Env: req.Env,
		Name: req.Name, ParentID: req.ParentID, Metadata: req.Metadata,
		WorkspaceID: h.resolveWS(r, req.WorkspaceID),
	}
	created, err := h.svc.RegisterEntity(icgapp.ContextWithActor(r.Context(), h.sessionID(r)), e)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, created)
}

// ─── icg.entity-get ───────────────────────────────────────────────────────────

type entityGetReq struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGHandlers) handleEntityGet(w http.ResponseWriter, r *http.Request) {
	var req entityGetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	e, err := h.svc.GetEntity(r.Context(), h.resolveWS(r, req.WorkspaceID), req.ID)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, e)
}

// ─── icg.entity-update ────────────────────────────────────────────────────────

type entityUpdateReq struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	ParentID    string          `json:"parent_id"`
	Metadata    json.RawMessage `json:"metadata"`
	WorkspaceID string          `json:"workspace_id"`
}

func (h *ICGHandlers) handleEntityUpdate(w http.ResponseWriter, r *http.Request) {
	var req entityUpdateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	patch := icg.Entity{Name: req.Name, ParentID: req.ParentID, Metadata: req.Metadata}
	updated, err := h.svc.UpdateEntity(icgapp.ContextWithActor(r.Context(), h.sessionID(r)), h.resolveWS(r, req.WorkspaceID), req.ID, patch)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, updated)
}

// ─── icg.entity-list ──────────────────────────────────────────────────────────

type entityListReq struct {
	Env              string               `json:"env"`
	TypeID           string               `json:"type_id"`
	ComplianceStatus icg.ComplianceStatus `json:"compliance_status"`
	WorkspaceID      string               `json:"workspace_id"`
}

func (h *ICGHandlers) handleEntityList(w http.ResponseWriter, r *http.Request) {
	var req entityListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	entities, err := h.svc.ListEntities(r.Context(), h.resolveWS(r, req.WorkspaceID), req.Env, req.TypeID, req.ComplianceStatus)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	if entities == nil {
		entities = []icg.Entity{}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"entities": entities, "count": len(entities)})
}

// ─── icg.edge-link ────────────────────────────────────────────────────────────

type edgeLinkReq struct {
	ID           string          `json:"id"`
	FromID       string          `json:"from_id"`
	ToID         string          `json:"to_id"`
	RelationType string          `json:"relation_type"`
	Metadata     json.RawMessage `json:"metadata"`
	WorkspaceID  string          `json:"workspace_id"`
}

func (h *ICGHandlers) handleEdgeLink(w http.ResponseWriter, r *http.Request) {
	var req edgeLinkReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.FromID == "" || req.ToID == "" || req.RelationType == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id, from_id, to_id, relation_type are required")
		return
	}
	e := icg.Edge{
		ID: req.ID, FromID: req.FromID, ToID: req.ToID,
		RelationType: req.RelationType, Metadata: req.Metadata,
		WorkspaceID: h.resolveWS(r, req.WorkspaceID),
		CreatedAt:   time.Now(),
	}
	created, err := h.svc.LinkEdge(icgapp.ContextWithActor(r.Context(), h.sessionID(r)), e)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, created)
}

// ─── icg.graph-view ───────────────────────────────────────────────────────────

type graphViewReq struct {
	Env         string `json:"env"`
	WorkspaceID string `json:"workspace_id"`
}

func (h *ICGHandlers) handleGraphView(w http.ResponseWriter, r *http.Request) {
	var req graphViewReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	graph, err := h.svc.GraphView(r.Context(), h.resolveWS(r, req.WorkspaceID), h.sessionID(r), req.Env)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, graph)
}

// ─── icg.gate-check ───────────────────────────────────────────────────────────

type gateCheckReq struct {
	Env            string `json:"env"`
	OverrideReason string `json:"override_reason"`
	WorkspaceID    string `json:"workspace_id"`
}

func (h *ICGHandlers) handleGateCheck(w http.ResponseWriter, r *http.Request) {
	var req gateCheckReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	sid := h.sessionID(r)
	if sid == "" {
		httputil.WriteError(w, http.StatusBadRequest, icg.ErrSessionIDRequired.Error())
		return
	}
	ws := h.resolveWS(r, req.WorkspaceID)
	if req.OverrideReason != "" {
		if err := h.svc.GateOverride(r.Context(), ws, sid, req.Env, req.OverrideReason); err != nil {
			httputil.WriteError(w, icgErr(err), err.Error())
			return
		}
	}
	result, err := h.svc.GateCheck(r.Context(), ws, sid, req.Env)
	if err != nil {
		httputil.WriteError(w, icgErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

// ─── error mapping ────────────────────────────────────────────────────────────

func icgErr(err error) int {
	switch {
	case errors.Is(err, icg.ErrEntityNotFound),
		errors.Is(err, icg.ErrEdgeNotFound),
		errors.Is(err, icg.ErrTypeNotFound),
		errors.Is(err, icg.ErrRelationTypeNotFound),
		errors.Is(err, icg.ErrPolicyNotFound):
		return http.StatusNotFound
	case errors.Is(err, icg.ErrDuplicateEntity),
		errors.Is(err, icg.ErrDuplicateEdge),
		errors.Is(err, icg.ErrEntityHasLinks),
		errors.Is(err, icg.ErrDuplicatePolicy):
		return http.StatusConflict
	case errors.Is(err, icg.ErrInvalidTypeID),
		errors.Is(err, icg.ErrInvalidParentID),
		errors.Is(err, icg.ErrIncompatibleRelation),
		errors.Is(err, icg.ErrSessionIDRequired),
		errors.Is(err, icg.ErrInvalidWorkspaceID),
		errors.Is(err, icg.ErrReasonRequired),
		errors.Is(err, icg.ErrUnknownPolicyRef),
		errors.Is(err, icg.ErrCredentialShapedMetadata),
		errors.Is(err, icg.ErrChecklistIncomplete):
		return http.StatusBadRequest
	case errors.Is(err, icg.ErrCorrectionUnavailable):
		return http.StatusServiceUnavailable
	case errors.Is(err, icg.ErrGateClosed):
		return http.StatusForbidden
	default:
		return http.StatusInternalServerError
	}
}
