// Package icghttp — icg.graph-view-export + GET /ui/icg-graph
// (CD-ICG-VIEWER-GRAPH-EXPORT): a CMDB-style visual export of the ICG graph,
// mirroring the disk-export + live-route pattern already validated by
// domainmap.view-export (internal/infra/httpapi/rag/domainmap_view_export.go)
// but with its own smaller, purpose-built template — ICG nodes need
// category/compliance/console-link concerns the code-graph template knows
// nothing about, so the two are kept separate rather than forcing a shared
// shape onto both domains.
package icghttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"path/filepath"
	"strings"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// icgGraphExportSource is satisfied by *icgapp.Service.
type icgGraphExportSource interface {
	GraphView(ctx context.Context, workspaceID, sessionID, env string) (icg.Graph, error)
	EnvWorkspace(ctx context.Context, workspaceID, env string) (bool, error)
}

// ICGGraphExportHandlers wires icg.graph-view-export (disk export) and the
// live-served GET /ui/icg-graph route into the mux.
type ICGGraphExportHandlers struct {
	svc    icgGraphExportSource
	wsRepo wsdomain.WorkspaceRepository
	bootWS string
}

// NewICGGraphExportHandlers returns handlers backed by the real service.
func NewICGGraphExportHandlers(svc icgGraphExportSource, wsRepo wsdomain.WorkspaceRepository, bootWS string) *ICGGraphExportHandlers {
	return &ICGGraphExportHandlers{svc: svc, wsRepo: wsRepo, bootWS: bootWS}
}

// Register attaches icg.graph-view-export and GET /ui/icg-graph to mux.
func (h *ICGGraphExportHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/icg.graph-view-export", h.handleGraphViewExport)
	mux.HandleFunc("GET /ui/icg-graph", h.handleGraphUI)
}

type graphViewExportReq struct {
	Env         string `json:"env"`
	WorkspaceID string `json:"workspace_id"`
}

type graphViewExportResp struct {
	Path      string `json:"path"`
	NodeCount int    `json:"node_count"`
	EdgeCount int    `json:"edge_count"`
}

// handleGraphViewExport writes <workspace_root>/icg-graph.html for the
// resolved workspace, after confirming it's linked to req.Env
// (icg.env-workspace-link) — an unlinked (workspace, env) pair fails with
// the same clear error RestoreSnapshotFromGit already uses, rather than
// guessing where to write. Unlike domainmap.view-export there is no
// caller-supplied root to confine: the destination is always the resolved
// workspace's own registered directory, never user input.
func (h *ICGGraphExportHandlers) handleGraphViewExport(w http.ResponseWriter, r *http.Request) {
	var req graphViewExportReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	workspaceID := resolveWorkspace(r, req.WorkspaceID, h.bootWS)

	linked, err := h.svc.EnvWorkspace(r.Context(), workspaceID, req.Env)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !linked {
		httputil.WriteError(w, http.StatusBadRequest,
			fmt.Sprintf("no workspace mapped for env %q — call icg.env-workspace-link first", req.Env))
		return
	}
	ws, err := h.wsRepo.FindByID(r.Context(), workspaceID)
	if err != nil || ws == nil {
		httputil.WriteError(w, http.StatusBadRequest, fmt.Sprintf("workspace %q not found", workspaceID))
		return
	}

	data, err := h.buildGraphData(r.Context(), workspaceID, sessionIDFromRequest(r), req.Env)
	if err != nil {
		httputil.WriteError(w, icgExportErr(err), err.Error())
		return
	}

	out, err := renderIcgGraphHTML(req.Env, data)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "render icg graph template failed")
		return
	}

	if ws.Directory == "" || !filepath.IsAbs(ws.Directory) {
		httputil.WriteError(w, http.StatusBadRequest, fmt.Sprintf("workspace %q has no absolute directory to export into", workspaceID))
		return
	}
	outPath := filepath.Join(ws.Directory, icgGraphFileName)
	if err := writeInsideRoot(ws.Directory, icgGraphFileName, out); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "write icg graph html failed")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, graphViewExportResp{
		Path: outPath, NodeCount: len(data.Nodes), EdgeCount: len(data.Edges),
	})
}

// handleGraphUI serves the graph live for req.Env within the resolved
// workspace — nothing is written to disk, so this works for any
// (workspace, env) pair icg.graph-view already works for, linked or not.
func (h *ICGGraphExportHandlers) handleGraphUI(w http.ResponseWriter, r *http.Request) {
	env := r.URL.Query().Get("env")
	if env == "" {
		http.Error(w, "env is required", http.StatusBadRequest)
		return
	}
	workspaceID := resolveWorkspace(r, r.URL.Query().Get("workspace_id"), h.bootWS)
	data, err := h.buildGraphData(r.Context(), workspaceID, sessionIDFromRequest(r), env)
	if err != nil {
		http.Error(w, err.Error(), icgExportErr(err))
		return
	}
	out, err := renderIcgGraphHTML(env, data)
	if err != nil {
		http.Error(w, "render icg graph template failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(out)
}

func (h *ICGGraphExportHandlers) buildGraphData(ctx context.Context, workspaceID, sessionID, env string) (icgapp.IcgGraphData, error) {
	graph, err := h.svc.GraphView(ctx, workspaceID, sessionID, env)
	if err != nil {
		return icgapp.IcgGraphData{}, err
	}
	return icgapp.BuildIcgGraphData(graph), nil
}

func sessionIDFromRequest(r *http.Request) string {
	return r.Header.Get("X-Ukar-Session-ID")
}

// icgExportErr maps a domain error to an HTTP status. Kept local (not shared
// with icghttp.icgErr in handler.go) since this file's only error source
// today is GraphView/EnvWorkspace — a bad env or an unresolvable workspace
// is a client error (400), any other failure is treated as internal (500).
func icgExportErr(err error) int {
	if err == nil {
		return http.StatusOK
	}
	if errors.Is(err, icg.ErrInvalidWorkspaceID) {
		return http.StatusBadRequest
	}
	if strings.Contains(err.Error(), "not found") || strings.Contains(err.Error(), "no workspace mapped") {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

// renderIcgGraphHTML injects env and data's JSON encoding into the embedded
// icg_graph.html template. The "</" escape mirrors renderGraphHTML's
// treatment in domainmap_view_export.go — an entity Name containing
// "</script>" (free-form, sourced from Terraform/CAI import or manual
// registration, never trusted) must not be able to prematurely close the
// surrounding <script> block.
func renderIcgGraphHTML(env string, data icgapp.IcgGraphData) ([]byte, error) {
	tmpl, err := icgGraphTemplateFS.ReadFile("templates/icg_graph.html")
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	safePayload := strings.ReplaceAll(string(payload), "</", "<\\/")
	out := strings.Replace(string(tmpl), "__ICG_GRAPH_DATA__", safePayload, 1)
	out = strings.ReplaceAll(out, "__ICG_ENV__", html.EscapeString(env))
	return []byte(out), nil
}
