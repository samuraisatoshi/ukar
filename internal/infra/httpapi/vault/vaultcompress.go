package vaulthttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/vault"
	infrainference "github.com/samuraisatoshi/ukar/internal/infra/inference"
)

// VaultCompressSvc is the surface needed by VaultCompressHandlers.
type VaultCompressSvc interface {
	ListDocuments(cmd vault.ListDocumentsCmd) ([]vault.VaultDocument, error)
	ListSections(cmd vault.ListSectionsCmd) ([]vault.VaultSection, error)
	ReadSection(cmd vault.ReadSectionCmd) (*vault.VaultSection, error)
	WriteSection(cmd vault.WriteSectionCmd) (*vault.VaultSection, error)
}

// VaultCompressHandlers dispatches vault.compress-folder.
type VaultCompressHandlers struct {
	svc       VaultCompressSvc
	completer inference.LocalInference
}

// NewVaultCompressHandlers constructs handlers.
// Uses OLLAMA_URL when set, else the claude CLI (headless) when available on
// PATH, else the noop completer below — dry_run=true still works either way
// (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY).
func NewVaultCompressHandlers(svc VaultCompressSvc) *VaultCompressHandlers {
	completer := infrainference.SelectCompleterOr(&vaultCompressNoop{})
	return &VaultCompressHandlers{svc: svc, completer: completer}
}

type vaultCompressNoop struct{}

func (n *vaultCompressNoop) Complete(_ context.Context, _ inference.CompletionRequest) (string, error) {
	return "", nil
}

// Register attaches the endpoint to mux.
func (h *VaultCompressHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/vault.compress-folder", h.handleCompressFolder)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type vaultCompressFolderReq struct {
	Folder      string `json:"folder"`
	OllamaModel string `json:"ollama_model"`
	DryRun      bool   `json:"dry_run"`
}

type vaultCompressCandidate struct {
	Path         string `json:"path"`
	SectionCount int    `json:"section_count"`
}

type vaultCompressFolderResp struct {
	Folder     string                   `json:"folder"`
	Candidates []vaultCompressCandidate `json:"candidates"`
	Compressed int                      `json:"compressed"`
	DryRun     bool                     `json:"dry_run"`
}

// ── Handler ──────────────────────────────────────────────────────────────────

func (h *VaultCompressHandlers) handleCompressFolder(w http.ResponseWriter, r *http.Request) {
	var req vaultCompressFolderReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Folder == "" {
		httputil.WriteError(w, http.StatusBadRequest, "folder is required")
		return
	}

	docs, err := h.svc.ListDocuments(vault.ListDocumentsCmd{Folder: req.Folder})
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	candidates := make([]vaultCompressCandidate, 0, len(docs))
	for _, d := range docs {
		secs, err := h.svc.ListSections(vault.ListSectionsCmd{Path: d.Path})
		if err != nil {
			continue
		}
		candidates = append(candidates, vaultCompressCandidate{Path: d.Path, SectionCount: len(secs)})
	}

	resp := vaultCompressFolderResp{
		Folder:     req.Folder,
		Candidates: candidates,
		DryRun:     req.DryRun,
	}

	if !req.DryRun {
		compressed := 0
		for _, c := range candidates {
			if err := h.compressDoc(r.Context(), c.Path); err != nil {
				slog.Error("vault compress-folder: compress doc failed", "path", c.Path, "err", err)
			} else {
				compressed++
			}
		}
		resp.Compressed = compressed
	}

	httputil.WriteJSON(w, http.StatusOK, resp)
}

func (h *VaultCompressHandlers) compressDoc(ctx context.Context, path string) error {
	secs, err := h.svc.ListSections(vault.ListSectionsCmd{Path: path})
	if err != nil {
		return err
	}
	var sb strings.Builder
	for _, s := range secs {
		sec, secErr := h.svc.ReadSection(vault.ReadSectionCmd{Path: path, HeadingPath: s.Heading})
		if secErr != nil {
			slog.Error("vault compress-folder: read section failed", "path", path, "heading", s.Heading, "err", secErr)
			continue
		}
		sb.WriteString(sec.Content)
		sb.WriteString("\n")
	}
	summary, err := h.completer.Complete(ctx, inference.CompletionRequest{
		System: "Summarise the following markdown document content concisely. Plain text, no headers.",
		Prompt: sb.String(),
	})
	if err != nil {
		return err
	}
	if strings.TrimSpace(summary) == "" {
		// Completer returned empty content (e.g. noop or model produced nothing).
		// Treat as skipped rather than writing a blank summary section.
		return errors.New("compressDoc: completer returned empty summary, skipping")
	}
	_, err = h.svc.WriteSection(vault.WriteSectionCmd{
		Path:    path,
		Heading: "Summary",
		Content: summary,
		Mode:    "replace",
	})
	return err
}
