package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/cloudprovider"
)

// GCPToolsDeps bundles the cloudprovider ports backing the GCP MCP tools.
// Provisioning may be nil when ADC / GOOGLE_CLOUD_PROJECT is not configured —
// the region advisors are static and are always available.
type GCPToolsDeps struct {
	Provisioning cloudprovider.ProvisioningService
	RegionAdvise cloudprovider.RegionAdvisorService
	MultiCloud   cloudprovider.MultiCloudAdvisorService
}

// GCPToolsHandlers serves the six EP-044 W2 GCP MCP tools (ukar-infra profile).
type GCPToolsHandlers struct{ d GCPToolsDeps }

// NewGCPToolsHandlers constructs GCPToolsHandlers.
func NewGCPToolsHandlers(d GCPToolsDeps) *GCPToolsHandlers { return &GCPToolsHandlers{d: d} }

// Register attaches every GCP tool endpoint to mux.
func (h *GCPToolsHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/gcp-resource-create", h.handleCreate)
	mux.HandleFunc("POST /tools/gcp-resource-list", h.handleList)
	mux.HandleFunc("POST /tools/gcp-resource-delete", h.handleDelete)
	mux.HandleFunc("POST /tools/gcp-iam-bind", h.handleIAMBind)
	mux.HandleFunc("POST /tools/gcp-region-advisor", h.handleRegionAdvisor)
	mux.HandleFunc("POST /tools/infra-region-advisor", h.handleInfraRegionAdvisor)
}

// ── Request / response DTOs ───────────────────────────────────────────────────

type gcpBindingDTO struct {
	Member string `json:"member"`
	Role   string `json:"role"`
}

type gcpCreateReq struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Region   string          `json:"region"`
	Project  string          `json:"project"`
	Bindings []gcpBindingDTO `json:"bindings"`
}

type gcpListReq struct {
	Project string `json:"project"`
	Type    string `json:"type"`
	Status  string `json:"status"`
}

type gcpRefReq struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Project string `json:"project"`
	Region  string `json:"region"`
}

type gcpIAMBindReq struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Project string `json:"project"`
	Region  string `json:"region"`
	Member  string `json:"member"`
	Role    string `json:"role"`
}

type regionAdvisorReq struct {
	RequireEUCompliance bool    `json:"requireEuCompliance"`
	OriginRegion        string  `json:"originRegion"`
	WeightLatency       float64 `json:"weightLatency"`
	WeightCost          float64 `json:"weightCost"`
	WeightCompliance    float64 `json:"weightCompliance"`
	TopN                int     `json:"topN"`
	Provider            string  `json:"provider"` // only used by infra-region-advisor
}

func (r regionAdvisorReq) toCriteria() cloudprovider.RegionCriteria {
	return cloudprovider.RegionCriteria{
		RequireEUCompliance: r.RequireEUCompliance,
		OriginRegion:        r.OriginRegion,
		WeightLatency:       r.WeightLatency,
		WeightCost:          r.WeightCost,
		WeightCompliance:    r.WeightCompliance,
		TopN:                r.TopN,
	}
}

type resourceView struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Region   string          `json:"region"`
	Project  string          `json:"project"`
	Status   string          `json:"status"`
	Bindings []gcpBindingDTO `json:"bindings,omitempty"`
}

// toView projects an aggregate to a wire DTO. CloudResource carries no secret
// material, so this is purely a presentation mapping (Region's value is exported
// via String()).
func gcpToView(r cloudprovider.CloudResource) resourceView {
	v := resourceView{
		ID:      r.ID,
		Type:    string(r.Type),
		Region:  r.Region.String(),
		Project: r.Project,
		Status:  string(r.Status),
	}
	for _, b := range r.IAMBindings {
		v.Bindings = append(v.Bindings, gcpBindingDTO{Member: b.Member, Role: b.Role})
	}
	return v
}

// ── Handlers ──────────────────────────────────────────────────────────────────

func (h *GCPToolsHandlers) handleCreate(w http.ResponseWriter, r *http.Request) {
	if !h.requireProvisioning(w) {
		return
	}
	var req gcpCreateReq
	if !decodeNoSecrets(w, r, &req) {
		return
	}
	res, ok := buildResource(w, req)
	if !ok {
		return
	}
	created, err := h.d.Provisioning.Create(r.Context(), res)
	if err != nil {
		writeError(w, provisionErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, gcpToView(created))
}

func (h *GCPToolsHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	if !h.requireProvisioning(w) {
		return
	}
	var req gcpListReq
	if !decodeNoSecrets(w, r, &req) {
		return
	}
	if req.Project == "" {
		writeError(w, http.StatusBadRequest, "project is required")
		return
	}
	filter := cloudprovider.ProvisioningFilter{
		Project: req.Project,
		Type:    cloudprovider.ResourceType(req.Type),
		Status:  cloudprovider.ResourceStatus(req.Status),
	}
	list, err := h.d.Provisioning.List(r.Context(), filter)
	if err != nil {
		writeError(w, provisionErr(err), err.Error())
		return
	}
	views := make([]resourceView, 0, len(list))
	for _, res := range list {
		views = append(views, gcpToView(res))
	}
	writeJSON(w, http.StatusOK, map[string]any{"resources": views, "count": len(views)})
}

func (h *GCPToolsHandlers) handleDelete(w http.ResponseWriter, r *http.Request) {
	if !h.requireProvisioning(w) {
		return
	}
	var req gcpRefReq
	if !decodeNoSecrets(w, r, &req) {
		return
	}
	region, _ := cloudprovider.NewRegion(req.Region)
	ref := cloudprovider.ResourceRef{
		ID:      req.ID,
		Type:    cloudprovider.ResourceType(req.Type),
		Project: req.Project,
		Region:  region,
	}
	if err := h.d.Provisioning.Delete(r.Context(), ref); err != nil {
		writeError(w, provisionErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted", "id": req.ID})
}

func (h *GCPToolsHandlers) handleIAMBind(w http.ResponseWriter, r *http.Request) {
	if !h.requireProvisioning(w) {
		return
	}
	var req gcpIAMBindReq
	if !decodeNoSecrets(w, r, &req) {
		return
	}
	if req.Member == "" || req.Role == "" {
		writeError(w, http.StatusBadRequest, "member and role are required")
		return
	}
	res, ok := buildResource(w, gcpCreateReq{ID: req.ID, Type: req.Type, Region: req.Region, Project: req.Project})
	if !ok {
		return
	}
	bound, err := h.d.Provisioning.BindIAM(r.Context(), res, req.Member, req.Role)
	if err != nil {
		writeError(w, provisionErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, gcpToView(bound))
}

func (h *GCPToolsHandlers) handleRegionAdvisor(w http.ResponseWriter, r *http.Request) {
	var req regionAdvisorReq
	if !decodeNoSecrets(w, r, &req) {
		return
	}
	recs, err := h.d.RegionAdvise.Recommend(r.Context(), req.toCriteria())
	if err != nil {
		writeError(w, advisorErr(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"provider": "gcp", "recommendations": recs})
}

func (h *GCPToolsHandlers) handleInfraRegionAdvisor(w http.ResponseWriter, r *http.Request) {
	var req regionAdvisorReq
	if !decodeNoSecrets(w, r, &req) {
		return
	}
	providers := []cloudprovider.ProviderName{cloudprovider.ProviderGCP, cloudprovider.ProviderAzure}
	if req.Provider != "" {
		p := cloudprovider.ProviderName(strings.ToLower(req.Provider))
		if !p.Valid() {
			writeError(w, http.StatusBadRequest, "unknown provider: "+req.Provider+" (valid: gcp, azure)")
			return
		}
		providers = []cloudprovider.ProviderName{p}
	}
	comparison := make(map[string]any, len(providers))
	for _, p := range providers {
		recs, err := h.d.MultiCloud.Recommend(r.Context(), p, req.toCriteria())
		if err != nil {
			writeError(w, advisorErr(err), err.Error())
			return
		}
		comparison[string(p)] = recs
	}
	writeJSON(w, http.StatusOK, map[string]any{"comparison": comparison})
}

// ── helpers ────────────────────────────────────────────────────────────────────

// requireProvisioning guards the four provisioning endpoints, returning a clear
// 412 when GCP provisioning is disabled (ADC / project not configured) instead
// of dereferencing a nil service.
func (h *GCPToolsHandlers) requireProvisioning(w http.ResponseWriter) bool {
	if h.d.Provisioning == nil {
		writeError(w, http.StatusPreconditionRequired,
			"GCP provisioning disabled: configure ADC and GOOGLE_CLOUD_PROJECT")
		return false
	}
	return true
}

// buildResource validates the create payload and constructs the aggregate.
func buildResource(w http.ResponseWriter, req gcpCreateReq) (cloudprovider.CloudResource, bool) {
	region, err := cloudprovider.NewRegion(req.Region)
	if err != nil {
		writeError(w, http.StatusBadRequest, "region is required")
		return cloudprovider.CloudResource{}, false
	}
	bindings := make([]cloudprovider.IAMBinding, 0, len(req.Bindings))
	for _, b := range req.Bindings {
		bindings = append(bindings, cloudprovider.IAMBinding{Member: b.Member, Role: b.Role})
	}
	res, err := cloudprovider.NewCloudResource(req.ID, cloudprovider.ResourceType(req.Type), region, req.Project, bindings)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return cloudprovider.CloudResource{}, false
	}
	return res, true
}

// forbiddenCredFields are top-level JSON keys that must never carry credential
// material into a tool call. UKAR authenticates via ADC exclusively; accepting a
// key in plaintext would violate OWASP A02 and org policy.
var forbiddenCredFields = map[string]bool{
	"credentials":         true,
	"private_key":         true,
	"privatekey":          true,
	"sa_key":              true,
	"service_account_key": true,
	"client_secret":       true,
	"access_token":        true,
	"secret":              true,
}

// decodeNoSecrets reads and decodes the request body while rejecting any payload
// that smuggles credential fields. It is the credential chokepoint for every GCP
// tool: SA keys are refused at the door, never parsed, never echoed.
func decodeNoSecrets(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBodyBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "cannot read request body")
		return false
	}
	var probe map[string]json.RawMessage
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &probe); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
			return false
		}
		for k := range probe {
			if forbiddenCredFields[strings.ToLower(strings.TrimSpace(k))] {
				writeError(w, http.StatusBadRequest,
					"credential fields are not accepted; UKAR uses ADC (rejected field: "+k+")")
				return false
			}
		}
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

// provisionErr maps cloudprovider provisioning sentinels to HTTP status codes.
func provisionErr(err error) int {
	switch {
	case errors.Is(err, cloudprovider.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, cloudprovider.ErrInvalidBinding),
		errors.Is(err, cloudprovider.ErrInvalidResourceType),
		errors.Is(err, cloudprovider.ErrEmptyID),
		errors.Is(err, cloudprovider.ErrEmptyProject),
		errors.Is(err, cloudprovider.ErrEmptyRegion):
		return http.StatusBadRequest
	case errors.Is(err, cloudprovider.ErrProvisionFailed):
		return http.StatusBadGateway
	default:
		return http.StatusInternalServerError
	}
}

// advisorErr maps region-advisor sentinels to HTTP status codes.
func advisorErr(err error) int {
	switch {
	case errors.Is(err, cloudprovider.ErrUnknownProvider):
		return http.StatusBadRequest
	case errors.Is(err, cloudprovider.ErrNoCompliantRegion):
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}
