package raghttp

import (
	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/wire"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"context"
	"errors"
	"net/http"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// ---------------------------------------------------------------------------
// Local service interfaces (allows handler tests to inject fakes without
// importing concrete infra adapters).
// ---------------------------------------------------------------------------

// domainmapAnalyzer is the subset of dmapp.AnalyzeService used by handlers.
type domainmapAnalyzer interface {
	Analyze(r *http.Request, opts domainmap.ExtractOptions) (domainmap.Snapshot, error)
}

// analyzeAdapter wraps AnalyzeService to match domainmapAnalyzer (ctx from request).
type analyzeAdapter struct{ svc *dmapp.AnalyzeService }

func (a *analyzeAdapter) Analyze(r *http.Request, opts domainmap.ExtractOptions) (domainmap.Snapshot, error) {
	return a.svc.Analyze(r.Context(), opts)
}

// domainmapQuerier is the subset of dmapp.QueryService used by handlers.
type domainmapQuerier interface {
	List(r *http.Request, workspaceID string) ([]domainmap.CodeEntity, error)
	WhereIs(r *http.Request, workspaceID, fqn string) (domainmap.CodeEntity, error)
	SemanticSearch(r *http.Request, workspaceID, query string, k int) ([]dmapp.ScoredEntity, error)
}

// queryAdapter wraps QueryService to match domainmapQuerier.
type queryAdapter struct{ svc *dmapp.QueryService }

func (q *queryAdapter) List(r *http.Request, ws string) ([]domainmap.CodeEntity, error) {
	return q.svc.List(r.Context(), ws)
}
func (q *queryAdapter) WhereIs(r *http.Request, ws, fqn string) (domainmap.CodeEntity, error) {
	return q.svc.WhereIs(r.Context(), ws, fqn)
}
func (q *queryAdapter) SemanticSearch(r *http.Request, ws, query string, k int) ([]dmapp.ScoredEntity, error) {
	return q.svc.SemanticSearch(r.Context(), ws, query, k)
}

// domainmapImpacter is the subset of dmapp.ImpactService used by handlers.
type domainmapImpacter interface {
	Impact(r *http.Request, ws, fqn string, kinds []domainmap.RelationKind, maxDepth int) ([]string, error)
}

// impactAdapter wraps ImpactService to match domainmapImpacter.
type impactAdapter struct{ svc *dmapp.ImpactService }

func (i *impactAdapter) Impact(r *http.Request, ws, fqn string, kinds []domainmap.RelationKind, maxDepth int) ([]string, error) {
	return i.svc.Impact(r.Context(), ws, fqn, kinds, maxDepth)
}

// ---------------------------------------------------------------------------
// DomainMapHandlers — thin JSON dispatch over the six Tier-A tools
// ---------------------------------------------------------------------------

// DomainMapHandlers bundles the six POST /tools/domainmap.* HTTP handlers.
// Each handler decodes JSON, calls the injected service, encodes the result,
// and maps domain errors to the appropriate HTTP status codes. No business
// logic lives here.
// vaultSearcher provides proactive vault context for entity lookups (CD-936).
type vaultSearcher interface {
	SearchWithVaultHits(ctx context.Context, workspaceID, query string, k int) (ragapp.SearchResult, error)
}

type DomainMapHandlers struct {
	analyzer      domainmapAnalyzer
	querier       domainmapQuerier
	impacter      domainmapImpacter
	viewRepo      domainmap.ViewRepo
	entityQuerier domainmap.EntityQuerier
	wsRepo        wsdomain.WorkspaceRepository
	vault         vaultSearcher // optional; populates vault_hits on entity responses
	// analyzeBase confines the analyze Root to a single operator-configured
	// directory subtree (path-traversal defence). Empty ⇒ analyze is refused.
	analyzeBase string
	// rootSvc resolves domainmap.analyze's root_name (EP-DOMAINMAP-MULTI-ROOT
	// card 4) and backs domainmap.roots-add/-list/-remove. Optional — nil in
	// NewTestHandlers callers that don't exercise domain-root registration;
	// handleAnalyze rejects root_name requests when nil.
	rootSvc *dmapp.DomainRootService
	// inference is the optional local LLM used ONLY as an advisory refiner by
	// domainmap.suggest-roots (CD-WEB-DOMAINMAP-WIZARD): it annotates the
	// deterministic suggestions, never produces an applied root. nil ⇒ the
	// suggest-roots response reports advisory unavailable rather than failing.
	inference  inference.LocalInference
	ontoImpact *dmapp.ImpactService
}

// WithInference wires the optional local-inference advisory used by
// domainmap.suggest-roots. Kept a setter (not a constructor parameter) so the
// many NewDomainMapHandlers call sites stay unchanged; absent ⇒ advisory off.
func (h *DomainMapHandlers) WithInference(inf inference.LocalInference) *DomainMapHandlers {
	h.inference = inf
	return h
}

// WithVaultSearcher wires proactive vault context into domainmap entity responses.
func (h *DomainMapHandlers) WithVaultSearcher(v vaultSearcher) *DomainMapHandlers {
	h.vault = v
	return h
}

// vaultHitsFor calls SearchWithVaultHits and returns results; nil on any failure.
func (h *DomainMapHandlers) vaultHitsFor(r *http.Request, workspaceID, query string) []ragapp.VaultHit {
	if h.vault == nil || workspaceID == "" || query == "" {
		return nil
	}
	res, err := h.vault.SearchWithVaultHits(r.Context(), workspaceID, query, 3)
	if err != nil {
		return nil
	}
	return res.VaultHits
}

// NewDomainMapHandlers wires the Tier-A handlers with the given services and
// repos. Returns a *DomainMapHandlers whose Register method attaches all six
// routes to a mux.
func NewDomainMapHandlers(
	analyze *dmapp.AnalyzeService,
	query *dmapp.QueryService,
	impact *dmapp.ImpactService,
	viewRepo domainmap.ViewRepo,
	entityQuerier domainmap.EntityQuerier,
	wsRepo wsdomain.WorkspaceRepository,
	analyzeBase string,
	rootSvc *dmapp.DomainRootService,
) *DomainMapHandlers {
	return &DomainMapHandlers{
		analyzer:      &analyzeAdapter{svc: analyze},
		querier:       &queryAdapter{svc: query},
		impacter:      &impactAdapter{svc: impact},
		ontoImpact:    impact,
		viewRepo:      viewRepo,
		entityQuerier: entityQuerier,
		wsRepo:        wsRepo,
		analyzeBase:   analyzeBase,
		rootSvc:       rootSvc,
	}
}

// NewTestHandlers constructs DomainMapHandlers from pre-adapted interface values.
// Exported for use in internal and external tests that supply in-memory fakes
// without concrete service types.
func NewTestHandlers(
	az domainmapAnalyzer,
	qr domainmapQuerier,
	im domainmapImpacter,
	vr domainmap.ViewRepo,
	eq domainmap.EntityQuerier,
	analyzeBase string,
) *DomainMapHandlers {
	return &DomainMapHandlers{
		analyzer:      az,
		querier:       qr,
		impacter:      im,
		viewRepo:      vr,
		entityQuerier: eq,
		analyzeBase:   analyzeBase,
	}
}

// Register attaches all Tier-A tool endpoints to mux under
// POST /tools/domainmap.<name>.
func (h *DomainMapHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/domainmap.analyze", h.handleAnalyze)
	mux.HandleFunc("POST /tools/domainmap.entity-list", h.handleEntityList)
	mux.HandleFunc("POST /tools/domainmap.where-is", h.handleWhereIs)
	mux.HandleFunc("POST /tools/domainmap.query", h.handleQuery)
	mux.HandleFunc("POST /tools/domainmap.impact", h.handleImpact)
	mux.HandleFunc("POST /tools/domainmap.view", h.handleView)
	mux.HandleFunc("POST /tools/domainmap.generate-ignore-file", h.handleGenerateIgnoreFile)
	mux.HandleFunc("POST /tools/domainmap.roots-add", h.handleRootsAdd)
	mux.HandleFunc("POST /tools/domainmap.roots-list", h.handleRootsList)
	mux.HandleFunc("POST /tools/domainmap.roots-remove", h.handleRootsRemove)
	mux.HandleFunc("POST /tools/domainmap.suggest-roots", h.handleSuggestRoots)
	mux.HandleFunc("POST /tools/domainmap.analyze-all", h.handleAnalyzeAll)
}

// ---------------------------------------------------------------------------
// Request / response types
// ---------------------------------------------------------------------------

type analyzeReq struct {
	Root        string `json:"root"`
	RootName    string `json:"root_name"`
	Mode        string `json:"mode"`
	WorkspaceID string `json:"workspace_id"`
	Language    string `json:"language"`
	Force       bool   `json:"force,omitempty"`
}

type entityListReq struct {
	WorkspaceID string `json:"workspace_id"`
}

type whereIsReq struct {
	WorkspaceID string `json:"workspace_id"`
	FQN         string `json:"fqn"`
}

type queryReq struct {
	WorkspaceID string `json:"workspace_id"`
	Query       string `json:"query"`
	K           int    `json:"k"`
	wire.Opts
}

type impactReq struct {
	WorkspaceID string   `json:"workspace_id"`
	FQN         string   `json:"fqn"`
	Kinds       []string `json:"kinds"`
	MaxDepth    int      `json:"max_depth"`
}

type viewReq struct {
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
}

// entityStub is the slim item shape for list endpoints (entity-list, view,
// card-context, implementors). Detail (file, package, line, …) is available
// via domainmap.where-is using the fqn key.
type entityStub struct {
	FQN  string `json:"fqn"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// entityListSlimResp is the {count, items:[stub]} slim envelope.
// VaultHits carries proactive vault scope-doc hits (CD-926); omitted when empty.
type entityListSlimResp struct {
	Count     int               `json:"count"`
	Items     []entityStub      `json:"items"`
	VaultHits []ragapp.VaultHit `json:"vault_hits,omitempty"`
}

// whereIsResp wraps a CodeEntity with optional vault enrichment.
type whereIsResp struct {
	domainmap.CodeEntity
	VaultHits []ragapp.VaultHit `json:"vault_hits,omitempty"`
}

// toEntityListSlim converts a []CodeEntity to a slim slim envelope.
func toEntityListSlim(entities []domainmap.CodeEntity) entityListSlimResp {
	stubs := make([]entityStub, len(entities))
	for i, e := range entities {
		stubs[i] = entityStub{FQN: e.FQN, Kind: string(e.Kind), Name: e.Name}
	}
	return entityListSlimResp{Count: len(stubs), Items: stubs}
}

type queryResp struct {
	Results []scoredEntityJSON `json:"results"`
}

type scoredEntityJSON struct {
	Entity domainmap.CodeEntity `json:"entity"`
	Score  float32              `json:"score"`
}

type impactResp struct {
	Impacted       []string              `json:"impacted"`
	Notice         string                `json:"notice,omitempty"`
	BusinessImpact *dmapp.BusinessImpact `json:"business_impact,omitempty"`
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

func (h *DomainMapHandlers) handleAnalyze(w http.ResponseWriter, r *http.Request) {
	var req analyzeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	opts, status, errMsg := resolveAnalyzeOptions(r.Context(), h.wsRepo, h.rootSvc, h.analyzeBase,
		req.WorkspaceID, req.Root, req.RootName, req.Language, req.Mode)
	if status != 0 {
		httputil.WriteError(w, status, errMsg)
		return
	}

	guard := CheckRemoteDomainMapBranchGuard(r.Context(), opts.Root, req.Force)
	if guard.Blocked {
		httputil.WriteError(w, http.StatusConflict, guard.Warning)
		return
	}

	snap, err := h.analyzer.Analyze(r, opts)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	notice := callNoticeFor(r.Context(), h.rootSvc, req.WorkspaceID)
	if guard.Warning != "" {
		if notice != "" {
			notice += " | " + guard.Warning
		} else {
			notice = guard.Warning
		}
	}
	httputil.WriteJSON(w, http.StatusOK, analyzeResp{Snapshot: snap, Notice: notice})
}

func (h *DomainMapHandlers) handleEntityList(w http.ResponseWriter, r *http.Request) {
	var req entityListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	entities, err := h.querier.List(r, req.WorkspaceID)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	slim := toEntityListSlim(entities)
	slim.VaultHits = h.vaultHitsFor(r, req.WorkspaceID, "scope doc card implementation")
	httputil.WriteJSON(w, http.StatusOK, slim)
}

func (h *DomainMapHandlers) handleWhereIs(w http.ResponseWriter, r *http.Request) {
	var req whereIsReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.FQN == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id and fqn are required")
		return
	}
	entity, err := h.querier.WhereIs(r, req.WorkspaceID, req.FQN)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	resp := whereIsResp{CodeEntity: entity}
	resp.VaultHits = h.vaultHitsFor(r, req.WorkspaceID, req.FQN)
	httputil.WriteJSON(w, http.StatusOK, resp)
}

func (h *DomainMapHandlers) handleQuery(w http.ResponseWriter, r *http.Request) {
	var req queryReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	f, fok := wireFormat(w, req.Opts)
	if !fok {
		return
	}
	if req.WorkspaceID == "" || req.Query == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id and query are required")
		return
	}
	k := req.K
	if k <= 0 {
		k = 10 // sensible default
	}
	if f != wire.FormatFull {
		k = briefK(req.K)
	}
	results, err := h.querier.SemanticSearch(r, req.WorkspaceID, req.Query, k)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	if f != wire.FormatFull {
		wire.Write(w, http.StatusOK, dmQueryBrief(results, req.Opts), req.Fields)
		return
	}
	resp := queryResp{Results: make([]scoredEntityJSON, 0, len(results))}
	for _, se := range results {
		resp.Results = append(resp.Results, scoredEntityJSON{Entity: se.Entity, Score: se.Score})
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

func (h *DomainMapHandlers) handleImpact(w http.ResponseWriter, r *http.Request) {
	var req impactReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.FQN == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id and fqn are required")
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
	impacted, err := h.impacter.Impact(r, req.WorkspaceID, req.FQN, kinds, maxDepth)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, impactResp{
		Impacted:       impacted,
		Notice:         callNoticeFor(r.Context(), h.rootSvc, req.WorkspaceID),
		BusinessImpact: h.businessImpactFor(r, req.WorkspaceID, req.FQN, impacted),
	})
}

func (h *DomainMapHandlers) businessImpactFor(r *http.Request, ws, rootFQN string, impacted []string) *dmapp.BusinessImpact {
	if h.ontoImpact == nil || ws == "" {
		return nil
	}
	res, err := h.ontoImpact.BusinessImpact(r.Context(), ws, rootFQN, impacted)
	if err != nil {
		return nil
	}
	return res
}

func (h *DomainMapHandlers) handleView(w http.ResponseWriter, r *http.Request) {
	var req viewReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" || req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id and name are required")
		return
	}
	view, err := h.viewRepo.Get(r.Context(), req.Name, req.WorkspaceID)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	entities, err := h.entityQuerier.Query(r.Context(), req.WorkspaceID, view.Query)
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, toEntityListSlim(entities))
}

// domainErr maps well-known domain sentinel errors to HTTP status codes.
// Unknown errors map to 500.
func domainErr(err error) int {
	switch {
	case errors.Is(err, domainmap.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, domainmap.ErrTypeCheckRequired):
		return http.StatusConflict
	case errors.Is(err, domainmap.ErrUnsupportedLanguage):
		return http.StatusUnprocessableEntity
	case errors.Is(err, domainmap.ErrFederateNotSupported):
		return http.StatusNotImplemented
	default:
		return http.StatusInternalServerError
	}
}
