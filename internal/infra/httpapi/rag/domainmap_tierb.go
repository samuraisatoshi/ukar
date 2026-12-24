package raghttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"errors"
	"net/http"
	"strings"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// ---------------------------------------------------------------------------
// Tier-B service interfaces
// ---------------------------------------------------------------------------

// tbImplementorQuerier exposes QueryService.Implementors for handler injection.
type tbImplementorQuerier interface {
	Implementors(r *http.Request, ws, interfaceFQN string) ([]domainmap.CodeEntity, error)
}

type tbImplQuerierAdapter struct{ svc *dmapp.QueryService }

func (a *tbImplQuerierAdapter) Implementors(r *http.Request, ws, iface string) ([]domainmap.CodeEntity, error) {
	return a.svc.Implementors(r.Context(), ws, iface)
}

// tbCrossImpacter exposes ImpactService.CrossImpact.
type tbCrossImpacter interface {
	CrossImpact(r *http.Request, ws, fqnA, fqnB string, kinds []domainmap.RelationKind, maxDepth int) ([]string, error)
}

type tbCrossImpactAdapter struct{ svc *dmapp.ImpactService }

func (a *tbCrossImpactAdapter) CrossImpact(r *http.Request, ws, fqnA, fqnB string, kinds []domainmap.RelationKind, max int) ([]string, error) {
	return a.svc.CrossImpact(r.Context(), ws, fqnA, fqnB, kinds, max)
}

// tbConformance exposes ConformanceService.Check and Gate.
type tbConformance interface {
	Check(r *http.Request, ws string) ([]domainmap.ConformanceResult, error)
	Gate(r *http.Request, ws string) (bool, []domainmap.ConformanceResult, error)
}

type tbConformanceAdapter struct{ svc *dmapp.ConformanceService }

func (a *tbConformanceAdapter) Check(r *http.Request, ws string) ([]domainmap.ConformanceResult, error) {
	return a.svc.Check(r.Context(), ws)
}
func (a *tbConformanceAdapter) Gate(r *http.Request, ws string) (bool, []domainmap.ConformanceResult, error) {
	return a.svc.Gate(r.Context(), ws)
}

// tbReporter exposes ReportService methods.
type tbReporter interface {
	SnapshotReport(r *http.Request, ws string) (domainmap.Snapshot, error)
	BaselineReport(r *http.Request, ws, baselineID string) (dmapp.BaselineDiff, error)
	CardContext(r *http.Request, ws string, files []string) ([]domainmap.CodeEntity, error)
	ContextBrief(r *http.Request, ws string) (dmapp.Brief, error)
	Federate(r *http.Request, ws string, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error)
}

type tbReporterAdapter struct{ svc *dmapp.ReportService }

func (a *tbReporterAdapter) SnapshotReport(r *http.Request, ws string) (domainmap.Snapshot, error) {
	return a.svc.SnapshotReport(r.Context(), ws)
}
func (a *tbReporterAdapter) BaselineReport(r *http.Request, ws, bid string) (dmapp.BaselineDiff, error) {
	return a.svc.BaselineReport(r.Context(), ws, bid)
}
func (a *tbReporterAdapter) CardContext(r *http.Request, ws string, files []string) ([]domainmap.CodeEntity, error) {
	return a.svc.CardContext(r.Context(), ws, files)
}
func (a *tbReporterAdapter) ContextBrief(r *http.Request, ws string) (dmapp.Brief, error) {
	return a.svc.ContextBrief(r.Context(), ws)
}
func (a *tbReporterAdapter) Federate(r *http.Request, ws string, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	return a.svc.Federate(r.Context(), ws, opts)
}

// tbResetter exposes ResetService.Reset.
type tbResetter interface {
	Reset(r *http.Request, ws string) (domainmap.VectorPurgeReport, error)
}

type tbResetAdapter struct{ svc *dmapp.ResetService }

func (a *tbResetAdapter) Reset(r *http.Request, ws string) (domainmap.VectorPurgeReport, error) {
	return a.svc.Reset(r.Context(), ws)
}

// ---------------------------------------------------------------------------
// DomainMapTierBHandlers — 16 Tier-B tools
// ---------------------------------------------------------------------------

// DomainMapTierBHandlers exposes the 16 Tier-B domain-map tools over HTTP.
// All handlers are thin JSON dispatchers with no business logic.
//
// Tool inventory (16):
//  1. implementors      — QueryService.Implementors (409 on ErrTypeCheckRequired)
//  2. cross-impact      — ImpactService.CrossImpact
//  3. conformance-check — ConformanceService.Check
//  4. gate-check        — ConformanceService.Gate
//  5. snapshot          — ReportService.SnapshotReport
//  6. baseline-report   — ReportService.BaselineReport
//  7. card-context      — ReportService.CardContext
//  8. context-brief     — ReportService.ContextBrief
//  9. federate          — ReportService.Federate → always 501
//
// 10. contract-register — ContractRepo.Save
// 11. contract-list     — ContractRepo.List
// 12. views             — ViewRepo.List
// 13. view-get          — ViewRepo.Get (returns view metadata, not query results)
// 14. entity-enrich     — AnalyzeService.Analyze (re-extract + re-enrich alias)
// 15. reset             — ResetService.Reset
// 16. dependents        — ImpactService.Dependents (reverse of cross-impact/Impact)

type DomainMapTierBHandlers struct {
	implQuerier  tbImplementorQuerier
	crossImpact  tbCrossImpacter
	dependents   tbDependents
	conformance  tbConformance
	reporter     tbReporter
	resetter     tbResetter
	contractRepo domainmap.ContractRepo
	viewRepo     domainmap.ViewRepo
	analyzer     domainmapAnalyzer // reuse Tier-A interface
	vault        vaultSearcher     // optional; populates vault_hits on implementors response
	wsRepo       wsdomain.WorkspaceRepository
	// analyzeBase confines handleEntityEnrich's Root the same way Tier-A's
	// handleAnalyze does — CD-DOMAINMAP-ANALYZE-CALLER-PARITY closed the
	// confineRoot bypass that previously let entity-enrich analyze any path.
	analyzeBase string
	rootSvc     *dmapp.DomainRootService
	scopedReset *DomainMapScopedResetHandlers // optional: selector branch of domainmap.reset
	ontoReport  *dmapp.ReportService
}

// NewDomainMapTierBHandlers wires the Tier-B handlers.
func NewDomainMapTierBHandlers(
	query *dmapp.QueryService,
	impact *dmapp.ImpactService,
	conf *dmapp.ConformanceService,
	report *dmapp.ReportService,
	reset *dmapp.ResetService,
	analyze *dmapp.AnalyzeService,
	contractRepo domainmap.ContractRepo,
	viewRepo domainmap.ViewRepo,
	wsRepo wsdomain.WorkspaceRepository,
	analyzeBase string,
	rootSvc *dmapp.DomainRootService,
) *DomainMapTierBHandlers {
	return &DomainMapTierBHandlers{
		implQuerier:  &tbImplQuerierAdapter{svc: query},
		crossImpact:  &tbCrossImpactAdapter{svc: impact},
		dependents:   &tbDependentsAdapter{svc: impact},
		conformance:  &tbConformanceAdapter{svc: conf},
		reporter:     &tbReporterAdapter{svc: report},
		ontoReport:   report,
		resetter:     &tbResetAdapter{svc: reset},
		analyzer:     &analyzeAdapter{svc: analyze},
		contractRepo: contractRepo,
		viewRepo:     viewRepo,
		wsRepo:       wsRepo,
		analyzeBase:  analyzeBase,
		rootSvc:      rootSvc,
	}
}

// WithVaultSearcher wires proactive vault context into implementors responses.
func (h *DomainMapTierBHandlers) WithVaultSearcher(v vaultSearcher) {
	h.vault = v
}

// NewTestTierBHandlers constructs from pre-adapted interfaces (for tests).
func NewTestTierBHandlers(
	iq tbImplementorQuerier,
	ci tbCrossImpacter,
	dp tbDependents,
	co tbConformance,
	rp tbReporter,
	rs tbResetter,
	az domainmapAnalyzer,
	cr domainmap.ContractRepo,
	vr domainmap.ViewRepo,
	wsRepo wsdomain.WorkspaceRepository,
	analyzeBase string,
	rootSvc *dmapp.DomainRootService,
) *DomainMapTierBHandlers {
	return &DomainMapTierBHandlers{
		implQuerier:  iq,
		crossImpact:  ci,
		dependents:   dp,
		conformance:  co,
		reporter:     rp,
		resetter:     rs,
		analyzer:     az,
		contractRepo: cr,
		viewRepo:     vr,
		wsRepo:       wsRepo,
		analyzeBase:  analyzeBase,
		rootSvc:      rootSvc,
	}
}

// Register attaches all 16 Tier-B routes to mux.
func (h *DomainMapTierBHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/domainmap.implementors", h.handleImplementors)
	mux.HandleFunc("POST /tools/domainmap.cross-impact", h.handleCrossImpact)
	mux.HandleFunc("POST /tools/domainmap.dependents", h.handleDependents)
	mux.HandleFunc("POST /tools/domainmap.conformance-check", h.handleConformanceCheck)
	mux.HandleFunc("POST /tools/domainmap.gate-check", h.handleGateCheck)
	mux.HandleFunc("POST /tools/domainmap.snapshot", h.handleSnapshot)
	mux.HandleFunc("POST /tools/domainmap.baseline-report", h.handleBaselineReport)
	mux.HandleFunc("POST /tools/domainmap.card-context", h.handleCardContext)
	mux.HandleFunc("POST /tools/domainmap.context-brief", h.handleContextBrief)
	mux.HandleFunc("POST /tools/domainmap.federate", h.handleFederate)
	mux.HandleFunc("POST /tools/domainmap.contract-register", h.handleContractRegister)
	mux.HandleFunc("POST /tools/domainmap.contract-list", h.handleContractList)
	mux.HandleFunc("POST /tools/domainmap.views", h.handleViews)
	mux.HandleFunc("POST /tools/domainmap.view-get", h.handleViewGet)
	mux.HandleFunc("POST /tools/domainmap.entity-enrich", h.handleEntityEnrich)
	mux.HandleFunc("POST /tools/domainmap.reset", h.handleReset)
}

// ---------------------------------------------------------------------------
// Request helpers
// ---------------------------------------------------------------------------

type workspaceReq struct {
	WorkspaceID string `json:"workspace_id"`
}

type baselineReq struct {
	WorkspaceID string `json:"workspace_id"`
	BaselineID  string `json:"baseline_id"`
}

type cardContextReq struct {
	WorkspaceID string   `json:"workspace_id"`
	Files       []string `json:"files"`
}

type crossImpactReq struct {
	WorkspaceID string   `json:"workspace_id"`
	FQNA        string   `json:"fqn_a"`
	FQNB        string   `json:"fqn_b"`
	Kinds       []string `json:"kinds"`
	MaxDepth    int      `json:"max_depth"`
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

func (h *DomainMapTierBHandlers) handleImplementors(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID  string `json:"workspace_id"`
		InterfaceFQN string `json:"interface_fqn"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.InterfaceFQN == "" {
		httputil.WriteError(w, 400, "workspace_id and interface_fqn are required")
		return
	}
	entities, err := h.implQuerier.Implementors(r, req.WorkspaceID, req.InterfaceFQN)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	slim := toEntityListSlim(entities)
	if h.vault != nil {
		if res, vErr := h.vault.SearchWithVaultHits(r.Context(), req.WorkspaceID, req.InterfaceFQN, 3); vErr == nil {
			slim.VaultHits = res.VaultHits
		}
	}
	httputil.WriteJSON(w, 200, slim)
}

func (h *DomainMapTierBHandlers) handleCrossImpact(w http.ResponseWriter, r *http.Request) {
	var req crossImpactReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.FQNA == "" || req.FQNB == "" {
		httputil.WriteError(w, 400, "workspace_id, fqn_a and fqn_b are required")
		return
	}
	maxDepth := req.MaxDepth
	if maxDepth <= 0 {
		maxDepth = 10
	}
	kinds := make([]domainmap.RelationKind, 0, len(req.Kinds))
	for _, k := range req.Kinds {
		kinds = append(kinds, domainmap.RelationKind(k))
	}
	impacted, err := h.crossImpact.CrossImpact(r, req.WorkspaceID, req.FQNA, req.FQNB, kinds, maxDepth)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, 200, impactResp{Impacted: impacted, Notice: callNoticeFor(r.Context(), h.rootSvc, req.WorkspaceID)})
}

func (h *DomainMapTierBHandlers) handleConformanceCheck(w http.ResponseWriter, r *http.Request) {
	var req workspaceReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, 400, "workspace_id is required")
		return
	}
	results, err := h.conformance.Check(r, req.WorkspaceID)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, 200, map[string]any{"results": results})
}

func (h *DomainMapTierBHandlers) handleGateCheck(w http.ResponseWriter, r *http.Request) {
	var req workspaceReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, 400, "workspace_id is required")
		return
	}
	passed, results, err := h.conformance.Gate(r, req.WorkspaceID)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, 200, map[string]any{"passed": passed, "results": results})
}

func (h *DomainMapTierBHandlers) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	var req workspaceReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, 400, "workspace_id is required")
		return
	}
	snap, err := h.reporter.SnapshotReport(r, req.WorkspaceID)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, 200, snap)
}

func (h *DomainMapTierBHandlers) handleBaselineReport(w http.ResponseWriter, r *http.Request) {
	var req baselineReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.BaselineID == "" {
		httputil.WriteError(w, 400, "workspace_id and baseline_id are required")
		return
	}
	diff, err := h.reporter.BaselineReport(r, req.WorkspaceID, req.BaselineID)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, 200, diff)
}

func (h *DomainMapTierBHandlers) handleCardContext(w http.ResponseWriter, r *http.Request) {
	var req cardContextReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, 400, "workspace_id is required")
		return
	}
	entities, err := h.reporter.CardContext(r, req.WorkspaceID, req.Files)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, 200, h.cardContextResponse(r, req.WorkspaceID, entities))
}

type cardContextOntoResp struct {
	Count    int                   `json:"count"`
	Items    []entityStub          `json:"items"`
	Ontology *dmapp.BusinessImpact `json:"ontology,omitempty"`
}

func (h *DomainMapTierBHandlers) cardContextResponse(r *http.Request, ws string, entities []domainmap.CodeEntity) any {
	slim := toEntityListSlim(entities)
	if h.ontoReport == nil {
		return slim
	}
	onto := h.ontoReport.CardOntology(r.Context(), ws, entities)
	if onto == nil {
		return slim
	}
	return cardContextOntoResp{Count: slim.Count, Items: slim.Items, Ontology: onto}
}

func (h *DomainMapTierBHandlers) handleContextBrief(w http.ResponseWriter, r *http.Request) {
	var req workspaceReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, 400, "workspace_id is required")
		return
	}
	brief, err := h.reporter.ContextBrief(r, req.WorkspaceID)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, 200, brief)
}

func (h *DomainMapTierBHandlers) handleFederate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		Root        string `json:"root"`
		Mode        string `json:"mode"`
		Language    string `json:"language"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	opts := domainmap.ExtractOptions{
		WorkspaceID: req.WorkspaceID,
		Root:        req.Root,
		Mode:        domainmap.ExtractMode(req.Mode),
		Language:    req.Language,
	}
	_, err := h.reporter.Federate(r, req.WorkspaceID, opts)
	if err == nil {
		httputil.WriteError(w, http.StatusNotImplemented, "federate not supported")
		return
	}
	// Federate always returns ErrFederateNotSupported → 501.
	httputil.WriteError(w, domainErr(err), err.Error())
}

// handleEntityEnrich is an alias for AnalyzeService.Analyze that is
// semantically focused on re-extraction + semantic enrichment of a workspace.
// The request and response are identical to domainmap.analyze (Tier-A).
func (h *DomainMapTierBHandlers) handleEntityEnrich(w http.ResponseWriter, r *http.Request) {
	var req analyzeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, 400, "workspace_id is required")
		return
	}

	opts, status, errMsg := resolveAnalyzeOptions(r.Context(), h.wsRepo, h.rootSvc, h.analyzeBase,
		req.WorkspaceID, req.Root, req.RootName, req.Language, req.Mode)
	if status != 0 {
		httputil.WriteError(w, status, errMsg)
		return
	}

	snap, err := h.analyzer.Analyze(r, opts)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, 200, snap)
}

func (h *DomainMapTierBHandlers) handleReset(w http.ResponseWriter, r *http.Request) {
	var req resetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, 400, "workspace_id is required")
		return
	}
	// Any selector field makes it a scoped reset, so a stray language or mode can never
	// turn into a full reset.
	if req.scoped() {
		if h.scopedReset == nil {
			httputil.WriteError(w, 500, "scoped reset is unavailable")
			return
		}
		h.scopedReset.serve(w, r, req)
		return
	}
	vectors, err := h.resetter.Reset(r, req.WorkspaceID)
	if errors.Is(err, domainmap.ErrVectorPurgeFailed) {
		httputil.WriteJSON(w, 200, resetResp{Reset: true, Vectors: toVectorsJSON(&vectors), PurgeFailed: true, Note: strings.TrimSpace(purgeFailedNote)})
		return
	}
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, 200, resetResp{Reset: true, Vectors: toVectorsJSON(&vectors)})
}
