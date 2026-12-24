package httpapi

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"

	ibomapp "github.com/samuraisatoshi/ukar/internal/app/ibom"
)

// IbomBOMSvc is the bill-of-materials use-case surface.
type IbomBOMSvc interface {
	Generate(ctx context.Context, workspaceDir, project, provider string) (interface{}, error)
}

// IbomVerifySvc is the infra-verify use-case surface.
type IbomVerifySvc interface {
	Verify(ctx context.Context, workspaceDir, provider, project string) (interface{}, error)
}

// IbomDeps bundles all dependencies for IbomHandlers.
type IbomDeps struct {
	BOM      *ibomapp.BillOfMaterialsService
	Verify   *ibomapp.InfraVerifyService
	Deps     *ibomapp.ServiceDepsService
	Port     *ibomapp.PortValidateService
	WorkRoot string
}

// IbomHandlers dispatches POST /tools/ibom.* requests.
type IbomHandlers struct{ d IbomDeps }

// NewIbomHandlers constructs IbomHandlers from its dependencies.
func NewIbomHandlers(d IbomDeps) *IbomHandlers { return &IbomHandlers{d: d} }

// Register attaches every ibom tool endpoint to mux.
func (h *IbomHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/ibom.bill-of-materials", h.handleBOM)
	mux.HandleFunc("POST /tools/ibom.infra-verify", h.handleInfraVerify)
	mux.HandleFunc("POST /tools/ibom.service-deps", h.handleServiceDeps)
	mux.HandleFunc("POST /tools/ibom.port-validate", h.handlePortValidate)
}

// ── Request types ─────────────────────────────────────────────────────────────

type ibomBOMReq struct {
	WorkspaceID  string `json:"workspaceId"`
	ManifestPath string `json:"manifestPath"`
	// Project and Provider are optional metadata labels propagated into the
	// BillOfMaterials output. ManifestPath is passed as the provider label so it
	// appears in the report; the BOM scanner itself always scans workspaceDir.
	Project  string `json:"project,omitempty"`
	Provider string `json:"provider,omitempty"`
}

type ibomVerifyReq struct {
	WorkspaceID string `json:"workspaceId"`
	Environment string `json:"environment"`
}

type ibomDepsReq struct {
	WorkspaceID string `json:"workspaceId"`
}

type ibomPortReq struct {
	WorkspaceID string `json:"workspaceId"`
}

// ── Handlers ──────────────────────────────────────────────────────────────────

func (h *IbomHandlers) handleBOM(w http.ResponseWriter, r *http.Request) {
	var req ibomBOMReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	workspaceDir := h.resolveWorkspace(req.WorkspaceID)
	// project: caller-supplied label (defaults to workspaceId for traceability).
	// provider: manifestPath when supplied, else caller-supplied provider field.
	// The BOM scanner reads workspaceDir directly; manifestPath is surfaced as
	// metadata only (BillOfMaterials.Provider) — it is not yet threaded into the
	// scanner's manifest reader which uses workspaceDir convention.
	project := req.Project
	if project == "" {
		project = req.WorkspaceID
	}
	provider := req.ManifestPath
	if provider == "" {
		provider = req.Provider
	}
	report, err := h.d.BOM.Generate(r.Context(), workspaceDir, project, provider)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *IbomHandlers) handleInfraVerify(w http.ResponseWriter, r *http.Request) {
	var req ibomVerifyReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	workspaceDir := h.resolveWorkspace(req.WorkspaceID)
	result, err := h.d.Verify.Verify(r.Context(), workspaceDir, "", req.WorkspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *IbomHandlers) handleServiceDeps(w http.ResponseWriter, r *http.Request) {
	var req ibomDepsReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	workspaceDir := h.resolveWorkspace(req.WorkspaceID)
	result, err := h.d.Deps.Analyze(r.Context(), workspaceDir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *IbomHandlers) handlePortValidate(w http.ResponseWriter, r *http.Request) {
	var req ibomPortReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspaceId is required")
		return
	}
	workspaceDir := h.resolveWorkspace(req.WorkspaceID)
	dockerfilePort := readDockerfilePort(workspaceDir)
	manifestPort := readManifestPort(workspaceDir)
	result := h.d.Port.Validate(r.Context(), dockerfilePort, manifestPort)
	writeJSON(w, http.StatusOK, result)
}

func (h *IbomHandlers) resolveWorkspace(id string) string {
	if id == "" || h.d.WorkRoot == "" {
		return h.d.WorkRoot
	}
	return h.d.WorkRoot + "/" + id
}

// ── Filesystem helpers (infra concern, lives here not in app) ─────────────────

var exposeRe = regexp.MustCompile(`(?im)^EXPOSE\s+(\d+)`)
var portRe = regexp.MustCompile(`(?m)^\s+port:\s*(\d+)`)

func readDockerfilePort(dir string) *int {
	for _, name := range []string{"Dockerfile", "Dockerfile.prod", "Dockerfile.dev"} {
		if p := parseFirstMatch(dir+"/"+name, exposeRe); p != nil {
			return p
		}
	}
	return nil
}

func readManifestPort(dir string) *int {
	if p := parseFirstMatch(dir+"/deploy.ukar.yaml", portRe); p != nil {
		return p
	}
	return parseFirstMatch(dir+"/deploy.ukar.yaml", portRe)
}

func parseFirstMatch(path string, re *regexp.Regexp) *int {
	f, err := os.Open(path)
	if err != nil {
		// A missing manifest is normal: the port is then unknown. Any other error must be visible (CD-SEC-UI-ROUTES-TOKEN-BYPASS-T04).
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("ibom: cannot read the manifest port", "path", path, "err", err)
		}
		return nil
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		m := re.FindStringSubmatch(scanner.Text())
		if len(m) > 1 {
			if n, err := strconv.Atoi(m[1]); err == nil {
				return &n
			}
		}
	}
	return nil
}

// ibomErr formats an error string for unused import prevention
var _ = fmt.Sprintf
var _ = strings.Contains
