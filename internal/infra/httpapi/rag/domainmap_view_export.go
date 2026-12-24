package raghttp

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// viewExportGraphBuilder is satisfied by dmapp.GraphExportService.
type viewExportGraphBuilder interface {
	BuildGraph(ctx context.Context, ws string, opts dmapp.GraphExportOptions) (dmapp.GraphData, error)
}

// viewExportDocAnnotator is satisfied by dmapp.DocCorrelationService.
type viewExportDocAnnotator interface {
	Annotate(ctx context.Context, ws string, nodes []dmapp.GraphNode, opts dmapp.DocCorrelationOptions) ([]dmapp.GraphNode, error)
}

// viewExportGitAnnotator is satisfied by dmapp.GitHistoryService.
type viewExportGitAnnotator interface {
	Annotate(ctx context.Context, repoRoot string, nodes []dmapp.GraphNode, opts dmapp.GitHistoryOptions) []dmapp.GraphNode
}

// viewExportTopologyBuilder is satisfied by dmapp.WorkspaceTopologyService.
type viewExportTopologyBuilder interface {
	BuildTopology(ctx context.Context, anyMemberWorkspaceID string) (dmapp.WorkspaceTopology, error)
}

// DomainMapViewExportHandlers wires domainmap.view-export (disk export) and
// the live-served /ui/domainmap-graph route into the mux.
type DomainMapViewExportHandlers struct {
	graph       viewExportGraphBuilder
	docs        viewExportDocAnnotator
	git         viewExportGitAnnotator
	topology    viewExportTopologyBuilder // nil disables the group (?group=1) view
	wsRepo      wsdomain.WorkspaceRepository
	analyzeBase string
}

// NewDomainMapViewExportHandlers returns handlers backed by the real services.
// topology may be nil to disable the group-topology view (CD-DOMAINMAP-WORKSPACE-TOPOLOGY).
func NewDomainMapViewExportHandlers(
	graph *dmapp.GraphExportService,
	docs *dmapp.DocCorrelationService,
	git *dmapp.GitHistoryService,
	topology *dmapp.WorkspaceTopologyService,
	wsRepo wsdomain.WorkspaceRepository,
	analyzeBase string,
) *DomainMapViewExportHandlers {
	return &DomainMapViewExportHandlers{
		graph: graph, docs: docs, git: git, topology: topology, wsRepo: wsRepo, analyzeBase: analyzeBase,
	}
}

// NewTestViewExportHandlers constructs DomainMapViewExportHandlers from
// pre-adapted interface values, for tests that supply in-memory fakes.
func NewTestViewExportHandlers(
	graph viewExportGraphBuilder,
	docs viewExportDocAnnotator,
	git viewExportGitAnnotator,
	topology viewExportTopologyBuilder,
	wsRepo wsdomain.WorkspaceRepository,
	analyzeBase string,
) *DomainMapViewExportHandlers {
	return &DomainMapViewExportHandlers{
		graph: graph, docs: docs, git: git, topology: topology, wsRepo: wsRepo, analyzeBase: analyzeBase,
	}
}

// Register attaches domainmap.view-export and GET /ui/domainmap-graph to mux.
func (h *DomainMapViewExportHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/domainmap.view-export", h.handleViewExport)
	mux.HandleFunc("GET /ui/domainmap-graph", h.handleGraphUI)
}

type viewExportReq struct {
	WorkspaceID       string `json:"workspace_id"`
	Root              string `json:"root,omitempty"`
	MaxNodes          int    `json:"max_nodes,omitempty"`
	ClusterDepth      int    `json:"cluster_depth,omitempty"`
	MaxDocsPerNode    int    `json:"max_docs_per_node,omitempty"`
	MaxCommitsPerNode int    `json:"max_commits_per_node,omitempty"`
}

type viewExportResp struct {
	Path                string `json:"path"`
	NodeCount           int    `json:"node_count"`
	EdgeCount           int    `json:"edge_count"`
	DocsOmittedCount    int    `json:"docs_omitted_count"`
	CommitsOmittedCount int    `json:"commits_omitted_count"`
}

// handleViewExport builds the package-level graph for req.WorkspaceID,
// annotates it with correlated kanban docs and git history, injects the
// result into the domainmap_graph.html template, and writes it to disk
// under a confined root — same confinement discipline as
// handleGenerateIgnoreFile (CD-DOMAINMAP-ROOTS-HARDENING): req.Root (or the
// resolved workspace directory) MUST already exist and resolve inside
// h.analyzeBase (or, failing that, inside the workspace's own directory).
func (h *DomainMapViewExportHandlers) handleViewExport(w http.ResponseWriter, r *http.Request) {
	var req viewExportReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	root := req.Root
	var wsDir string
	wsFound := false
	if h.wsRepo != nil {
		ws, wsErr := h.wsRepo.FindByID(r.Context(), req.WorkspaceID)
		if wsErr == nil && ws != nil {
			wsDir = ws.Directory
			wsFound = true
		}
		if root == "" {
			if !wsFound {
				httputil.WriteError(w, http.StatusBadRequest, "workspace not found and root not provided")
				return
			}
			root = wsDir
		}
	}
	if root == "" {
		httputil.WriteError(w, http.StatusBadRequest, "root is required")
		return
	}

	cleanRoot, cerr := confineRoot(h.analyzeBase, root)
	if cerr != nil && wsDir != "" {
		cleanRoot, cerr = confineRoot(wsDir, root)
	}
	if cerr != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid or out-of-base root")
		return
	}
	root = cleanRoot

	data, docsOmitted, commitsOmitted, err := h.buildAnnotatedPackageGraph(r.Context(), req.WorkspaceID, root, dmapp.GraphExportOptions{
		MaxNodes: req.MaxNodes, ClusterDepth: req.ClusterDepth,
	}, dmapp.DocCorrelationOptions{MaxDocsPerNode: req.MaxDocsPerNode}, dmapp.GitHistoryOptions{MaxCommitsPerNode: req.MaxCommitsPerNode})
	if err != nil {
		httputil.WriteError(w, domainErr(err), err.Error())
		return
	}

	html, err := renderGraphHTML(req.WorkspaceID, data, false, false, "/ui/domainmap-graph")
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "render graph template failed")
		return
	}

	outPath := filepath.Join(root, "domainmap-graph.html")
	if err := os.WriteFile(outPath, html, 0o644); err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "write graph html failed")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, viewExportResp{
		Path:                outPath,
		NodeCount:           len(data.Nodes),
		EdgeCount:           len(data.Edges),
		DocsOmittedCount:    docsOmitted,
		CommitsOmittedCount: commitsOmitted,
	})
}

// buildAnnotatedPackageGraph runs the full package-level pipeline (aggregate
// -> correlate kanban docs -> collect git history) shared by handleViewExport
// (writes to disk) and handleGraphUI (serves live). root is the git repo
// root used for history collection — the disk-export handler has already
// confined it; handleGraphUI passes the resolved workspace directory as-is
// (GitHistoryService itself no-ops gracefully on a bad/missing repo).
func (h *DomainMapViewExportHandlers) buildAnnotatedPackageGraph(
	ctx context.Context, workspaceID, root string,
	graphOpts dmapp.GraphExportOptions, docOpts dmapp.DocCorrelationOptions, gitOpts dmapp.GitHistoryOptions,
) (dmapp.GraphData, int, int, error) {
	data, err := h.graph.BuildGraph(ctx, workspaceID, graphOpts)
	if err != nil {
		return dmapp.GraphData{}, 0, 0, err
	}

	nodes := data.Nodes
	if h.docs != nil {
		nodes, err = h.docs.Annotate(ctx, workspaceID, nodes, docOpts)
		if err != nil {
			return dmapp.GraphData{}, 0, 0, err
		}
	}
	if h.git != nil {
		nodes = h.git.Annotate(ctx, root, nodes, gitOpts)
	}
	data.Nodes = nodes

	docsOmitted, commitsOmitted := 0, 0
	for _, n := range data.Nodes {
		docsOmitted += n.DocsOmitted
		if n.Git != nil {
			commitsOmitted += n.Git.Omitted
		}
	}
	return data, docsOmitted, commitsOmitted, nil
}

// handleGraphUI serves the graph same-origin under /ui/ (which
// RequireToken already exempts from auth, same as the SPA) so the page's
// live RAG/domain-map search panel can fetch /tools/* without hitting
// browser CORS preflight — no CORS handling exists anywhere in ukar-core,
// and adding permissive CORS alongside the existing loopback-bypass would
// let any site the user's browser visits query their local UKAR instance
// unauthenticated (CD-DOMAINMAP-WORKSPACE-TOPOLOGY design decision).
// ?group=1 renders the workspace-topology level; its absence renders the
// current single-workspace package-level view (same as domainmap.view-export,
// minus the disk write).
func (h *DomainMapViewExportHandlers) handleGraphUI(w http.ResponseWriter, r *http.Request) {
	workspaceID := r.URL.Query().Get("workspace_id")
	if workspaceID == "" {
		http.Error(w, "workspace_id is required", http.StatusBadRequest)
		return
	}
	groupMode := r.URL.Query().Get("group") == "1"

	var data dmapp.GraphData
	if groupMode {
		if h.topology == nil {
			http.Error(w, "workspace topology view is not configured", http.StatusNotImplemented)
			return
		}
		topo, err := h.topology.BuildTopology(r.Context(), workspaceID)
		if err != nil {
			http.Error(w, err.Error(), domainErr(err))
			return
		}
		data = topologyToGraphData(topo)
	} else {
		wsDir := ""
		if h.wsRepo != nil {
			if ws, err := h.wsRepo.FindByID(r.Context(), workspaceID); err == nil && ws != nil {
				wsDir = ws.Directory
			}
		}
		var err error
		data, _, _, err = h.buildAnnotatedPackageGraph(r.Context(), workspaceID, wsDir,
			dmapp.GraphExportOptions{}, dmapp.DocCorrelationOptions{}, dmapp.GitHistoryOptions{})
		if err != nil {
			http.Error(w, err.Error(), domainErr(err))
			return
		}
	}

	// CD-WEB-CODEBASE-EXPLORER-W1: JSON variant for the Lit console's Codebase
	// view — same GraphData the HTML template renders, served as JSON so the SPA
	// draws its own graph + property sidebar. HTML path below is unchanged.
	if r.URL.Query().Get("format") == "json" {
		httputil.WriteJSON(w, http.StatusOK, data)
		return
	}

	out, err := renderGraphHTML(workspaceID, data, groupMode, true, "/ui/domainmap-graph")
	if err != nil {
		http.Error(w, "render graph template failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(out)
}

// topologyToGraphData maps a WorkspaceTopology onto the same GraphData shape
// the template already renders for package-level graphs — the render engine
// (force simulation, clustering, panel) is agnostic to what a node
// represents, so no separate template is needed. An orchestrator's Count is
// its member count (so it renders larger than its components); every other
// node gets Count 1. Group is the workspace Type, reusing the existing
// clustering-by-group visual language to separate "the orchestrator" from
// "its components".
//
// Edges are aggregated by (Source, Target, Kind) into a single GraphEdge with
// Weight = number of underlying WorkspaceEdge — the same convention
// graph_export_service.go already uses for package-level edges (CD-DOMAINMAP-
// GROUP-EDGE-WEIGHT). WorkspaceEdge is deduplicated upstream by
// (source,target,kind,label) — Label is the real contract ID, so two
// workspaces genuinely connected by N distinct contracts produce N
// WorkspaceEdge entries; without this aggregation the panel rendered N
// identical-looking rows instead of one "N×" row.
func topologyToGraphData(t dmapp.WorkspaceTopology) dmapp.GraphData {
	nodes := make([]dmapp.GraphNode, 0, len(t.Workspaces))
	for _, wnode := range t.Workspaces {
		count := 1
		if wnode.Type == "orchestrator" {
			count = len(t.Workspaces)
		}
		nodes = append(nodes, dmapp.GraphNode{
			ID: wnode.ID, Pkg: wnode.ID, Label: wnode.Name, Count: count, Group: wnode.Type,
		})
	}

	type edgeKey struct{ source, target, kind string }
	weight := make(map[edgeKey]int, len(t.Edges))
	order := make([]edgeKey, 0, len(t.Edges))
	for _, e := range t.Edges {
		k := edgeKey{e.Source, e.Target, e.Kind}
		if weight[k] == 0 {
			order = append(order, k)
		}
		weight[k]++
	}
	edges := make([]dmapp.GraphEdge, 0, len(order))
	for _, k := range order {
		edges = append(edges, dmapp.GraphEdge{Source: k.source, Target: k.target, Kind: k.kind, Weight: weight[k]})
	}
	return dmapp.GraphData{Nodes: nodes, Edges: edges}
}

// renderGraphHTML injects workspaceID, data's JSON encoding, and the
// group/package/live view flags into the embedded domainmap_graph.html
// template, replacing its placeholders. basePath is the page's own URL path,
// used by the template to build the navigation link between the group and
// package views (e.g. "/ui/domainmap-graph"). liveMode gates the template's
// live-search panel (rag.search/rag.snippet/domainmap.query). No page gets the API token.
func renderGraphHTML(workspaceID string, data dmapp.GraphData, groupMode, liveMode bool, basePath string) ([]byte, error) {
	tmpl, err := graphTemplateFS.ReadFile("templates/domainmap_graph.html")
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	// Escape "</" so a string field containing "</script>" (a git commit
	// message, a card title/description, a doc's rendered HTML — none of
	// it trusted) can never prematurely close the surrounding <script>
	// block: the HTML tokenizer scans for that sequence before JS ever
	// parses the content, so this must be neutralised at the byte level,
	// not left to JSON string-escaping (which does not touch '/').
	safePayload := strings.ReplaceAll(string(payload), "</", "<\\/")
	out := strings.Replace(string(tmpl), "__GRAPH_DATA__", safePayload, 1)
	out = strings.ReplaceAll(out, "__WORKSPACE_ID__", html.EscapeString(workspaceID))
	out = strings.ReplaceAll(out, "__GROUP_MODE__", strconv.FormatBool(groupMode))
	out = strings.ReplaceAll(out, "__BASE_PATH__", html.EscapeString(basePath))
	out = strings.ReplaceAll(out, "__LIVE_MODE__", strconv.FormatBool(liveMode))

	// The page never holds the API token (CD-SEC-UI-ROUTES-TOKEN-BYPASS). The live panel then calls with no header.
	out = strings.ReplaceAll(out, "__UKAR_TOKEN_JSON__", "null")

	return []byte(out), nil
}
