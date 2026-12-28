package portabilityhttp

import (
	"context"
	"errors"
	"net/http"
	"strings"

	portapp "github.com/samuraisatoshi/ukar/internal/app/portability"
	portdom "github.com/samuraisatoshi/ukar/internal/domain/portability"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ExporterService exports a workspace into a verified Tipiti archive.
type ExporterService interface {
	Export(ctx context.Context, req portapp.ExportRequest) (portapp.ExportResult, error)
}

// ImporterService imports a workspace directly from a Tipiti NFSv3 mount.
type ImporterService interface {
	Import(ctx context.Context, req portapp.ImportRequest) (portapp.ImportResult, error)
}

// Handlers exposes workspace export and zero-extract NFSv3 import endpoints.
type Handlers struct {
	exporter    ExporterService
	importer    ImporterService
	ukarVersion string
}

// NewHandlers constructs handlers for workspace portability endpoints.
func NewHandlers(exporter ExporterService, importer ImporterService, ukarVersion string) *Handlers {
	return &Handlers{exporter: exporter, importer: importer, ukarVersion: ukarVersion}
}

// Register attaches canonical /tools/workspace.* and /api/workspace/* routes.
func (h *Handlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/workspace.export", h.handleExport)
	mux.HandleFunc("POST /api/workspace/export", h.handleExport)
	mux.HandleFunc("POST /tools/workspace.import", h.handleImport)
	mux.HandleFunc("POST /api/workspace/import", h.handleImport)
}

type wsExportReq struct {
	WorkspaceID       string `json:"workspace_id"`
	OutputPath        string `json:"output_path"`
	Profile           string `json:"profile,omitempty"`
	Recipient         string `json:"recipient,omitempty"`
	PassphraseFile    string `json:"passphrase_file,omitempty"`
	IncludeSecrets    bool   `json:"include_secrets,omitempty"`
	IncludeEmbeddings bool   `json:"include_embeddings,omitempty"`
}

type wsImportReq struct {
	ArchivePath       string `json:"archive_path"`
	TargetDir         string `json:"target_dir"`
	TargetWorkspaceID string `json:"target_workspace_id,omitempty"`
	TargetGitRoot     string `json:"target_git_root,omitempty"`
	ConflictPolicy    string `json:"conflict_policy,omitempty"`
	Identity          string `json:"identity,omitempty"`
	PassphraseFile    string `json:"passphrase_file,omitempty"`
	BufferSize        string `json:"buffer_size,omitempty"`
	OverwriteVault    bool   `json:"overwrite_vault,omitempty"`
}

func (h *Handlers) handleExport(w http.ResponseWriter, r *http.Request) {
	if h.exporter == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "workspace exporter is not configured")
		return
	}
	var req wsExportReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.WorkspaceID) == "" || strings.TrimSpace(req.OutputPath) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id and output_path are required")
		return
	}
	res, err := h.exporter.Export(r.Context(), portapp.ExportRequest{
		WorkspaceID: req.WorkspaceID,
		OutputPath:  req.OutputPath,
		Profile:     portdom.CompressionProfile(req.Profile),
		Crypto: portdom.CryptoCreateOpts{
			Recipient:      req.Recipient,
			PassphraseFile: req.PassphraseFile,
		},
		IncludeSecrets:    req.IncludeSecrets,
		IncludeEmbeddings: req.IncludeEmbeddings,
		UkarVersion:       h.ukarVersion,
	})
	if err != nil {
		httputil.WriteError(w, portabilityErrStatus(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}

func (h *Handlers) handleImport(w http.ResponseWriter, r *http.Request) {
	if h.importer == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "workspace importer is not configured")
		return
	}
	var req wsImportReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.ArchivePath) == "" || strings.TrimSpace(req.TargetDir) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "archive_path and target_dir are required")
		return
	}
	res, err := h.importer.Import(r.Context(), portapp.ImportRequest{
		ArchivePath:       req.ArchivePath,
		TargetDir:         req.TargetDir,
		TargetWorkspaceID: req.TargetWorkspaceID,
		TargetGitRoot:     req.TargetGitRoot,
		ConflictPolicy:    portdom.ConflictPolicy(req.ConflictPolicy),
		OverwriteVault:    req.OverwriteVault,
		BufferSize:        req.BufferSize,
		Crypto: portdom.CryptoOpenOpts{
			Identity:       req.Identity,
			PassphraseFile: req.PassphraseFile,
		},
	})
	if err != nil {
		httputil.WriteError(w, portabilityErrStatus(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, res)
}

func portabilityErrStatus(err error) int {
	switch {
	case errors.Is(err, portdom.ErrWorkspaceCollision), errors.Is(err, portdom.ErrDirectoryConflict):
		return http.StatusConflict
	case errors.Is(err, portdom.ErrInvalidProfile),
		errors.Is(err, portdom.ErrInvalidBundle),
		errors.Is(err, portdom.ErrPathTraversal),
		errors.Is(err, portdom.ErrSchemaMismatch),
		errors.Is(err, portdom.ErrVaultNotEmpty),
		errors.Is(err, portdom.ErrDirtySchema):
		return http.StatusBadRequest
	case errors.Is(err, portdom.ErrWorkspaceNotFound):
		return http.StatusNotFound
	case errors.Is(err, portdom.ErrCorruptArchive), errors.Is(err, portdom.ErrImportLoadFailed):
		return http.StatusUnprocessableEntity
	case errors.Is(err, portdom.ErrTipitiNotFound):
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}
