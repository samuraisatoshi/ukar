package webui

import (
	"bytes"
	"encoding/json"
	"html/template"
	"net/http"
	"strconv"
	"strings"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/gitstate"
)

const wsPageSize = 20

// workspaceListData is the template context for /ui/workspaces.
type workspaceListData struct {
	Workspaces []*workspace.Workspace
	Tree       []*appworkspace.Node
	Page       int
	HasNext    bool
}

// workspaceDetailData is the template context for /ui/workspaces/{id}.
type workspaceDetailData struct {
	WS         *workspace.Workspace
	MaskedEnvs map[string]string
	GitState   gitstate.State
	Components []*workspace.Workspace
}

// maskValue hides secrets: keys containing SECRET/KEY/TOKEN/PASSWORD get "••••••••".
func maskValue(k, v string) string {
	up := strings.ToUpper(k)
	for _, needle := range []string{"SECRET", "KEY", "TOKEN", "PASSWORD", "PASS", "CREDENTIAL"} {
		if strings.Contains(up, needle) {
			return "••••••••"
		}
	}
	return v
}

func maskedEnvs(envs map[string]string) map[string]string {
	out := make(map[string]string, len(envs))
	for k, v := range envs {
		out[k] = maskValue(k, v)
	}
	return out
}

// ── list ──────────────────────────────────────────────────────────────────────

func (h *UIHandlers) handleWorkspaceList(w http.ResponseWriter, r *http.Request) {
	if h.wsRepo == nil {
		h.render(w, "workspaces", "Workspaces", workspaceListData{})
		return
	}

	page := 1
	if p := r.URL.Query().Get("page"); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n > 0 {
			page = n
		}
	}

	all, err := h.wsRepo.List(r.Context(), "")
	if err != nil {
		http.Error(w, "failed to list workspaces", http.StatusInternalServerError)
		return
	}

	offset := (page - 1) * wsPageSize
	if offset > len(all) {
		offset = len(all)
	}
	end := offset + wsPageSize
	hasNext := end < len(all)
	if end > len(all) {
		end = len(all)
	}

	var tree []*appworkspace.Node
	if h.wsSvc != nil {
		tree, _ = h.wsSvc.BuildTree(r.Context())
	}

	h.render(w, "workspaces", "Workspaces", workspaceListData{
		Workspaces: all[offset:end],
		Tree:       tree,
		Page:       page,
		HasNext:    hasNext,
	})
}

// ── detail ────────────────────────────────────────────────────────────────────

func (h *UIHandlers) handleWorkspaceDetail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" || h.wsRepo == nil {
		http.NotFound(w, r)
		return
	}

	ws, err := h.wsRepo.FindByID(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	gs := gitstate.Read(ws.Directory)

	var components []*workspace.Workspace
	if h.wsDepRepo != nil {
		deps, _ := h.wsDepRepo.FindDeps(r.Context(), id)
		for _, d := range deps {
			if d.DepType == "component" {
				child, err := h.wsRepo.FindByID(r.Context(), d.TargetID)
				if err == nil {
					components = append(components, child)
				}
			}
		}
	}

	h.render(w, "workspace_detail", "Workspace — "+ws.Name, workspaceDetailData{
		WS:         ws,
		MaskedEnvs: maskedEnvs(ws.Envs),
		GitState:   gs,
		Components: components,
	})
}

// ── patch ─────────────────────────────────────────────────────────────────────

type patchWorkspaceReq struct {
	Name            string `json:"name"`
	ActiveEnv       string `json:"active_env"`
	Description     string `json:"description"`
	PrimaryLanguage string `json:"primary_language"`
	TechStack       string `json:"tech_stack"`
	DeployTarget    string `json:"deploy_target"`
	RepoType        string `json:"repo_type"`
}

func (h *UIHandlers) handleWorkspacePatch(w http.ResponseWriter, r *http.Request) {
	if h.wsRepo == nil {
		http.Error(w, "workspace repo not available", http.StatusServiceUnavailable)
		return
	}

	id := r.PathValue("id")
	ws, err := h.wsRepo.FindByID(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	var req patchWorkspaceReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}

	name := ws.Name
	if req.Name != "" {
		name = req.Name
	}
	desc := ws.Description
	if req.Description != "" {
		desc = req.Description
	}
	lang := ws.PrimaryLanguage
	if req.PrimaryLanguage != "" {
		lang = req.PrimaryLanguage
	}
	stack := ws.TechStack
	if req.TechStack != "" {
		stack = splitTrimmed(req.TechStack)
	}
	deploy := ws.DeployTarget
	if req.DeployTarget != "" {
		deploy = workspace.DeployTarget(req.DeployTarget)
	}
	repoType := ws.RepoType
	if req.RepoType != "" {
		repoType = workspace.RepoType(req.RepoType)
	}
	ws.Update(name, desc, lang, stack, deploy, repoType)


	if req.ActiveEnv != "" {
		if err := ws.SetActiveEnv(req.ActiveEnv); err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
	}

	if err := h.wsRepo.Save(r.Context(), ws); err != nil {
		http.Error(w, "save failed", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<span class="text-green-600 text-xs">✓ saved</span>`))
}


// ── create ────────────────────────────────────────────────────────────────────

func (h *UIHandlers) handleWorkspaceCreate(w http.ResponseWriter, r *http.Request) {
	if h.wsSvc == nil {
		http.Error(w, "workspace service not available", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(r.FormValue("id"))
	name := strings.TrimSpace(r.FormValue("name"))
	dir := strings.TrimSpace(r.FormValue("directory"))
	if id == "" || name == "" || dir == "" {
		writeFormError(w, "ID, Name and Directory are required")
		return
	}

	if _, err := h.wsSvc.Register(r.Context(), id, name, dir); err != nil {
		writeFormError(w, err.Error())
		return
	}

	// Trigger htmx list refresh by returning a redirect header.
	w.Header().Set("HX-Redirect", "/ui/workspaces")
	w.WriteHeader(http.StatusOK)
}

// ── delete ────────────────────────────────────────────────────────────────────

func (h *UIHandlers) handleWorkspaceDelete(w http.ResponseWriter, r *http.Request) {
	if h.wsRepo == nil {
		http.Error(w, "workspace repo not available", http.StatusServiceUnavailable)
		return
	}
	id := r.PathValue("id")
	if err := h.wsRepo.Delete(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("HX-Redirect", "/ui/workspaces")
	w.WriteHeader(http.StatusOK)
}

// ── tree (JSON for htmx/JS) ───────────────────────────────────────────────────

func (h *UIHandlers) handleWorkspaceTree(w http.ResponseWriter, r *http.Request) {
	if h.wsSvc == nil {
		http.Error(w, "workspace service not available", http.StatusServiceUnavailable)
		return
	}
	tree, err := h.wsSvc.BuildTree(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(tree)
}

// ── component link/unlink ─────────────────────────────────────────────────────

func (h *UIHandlers) handleComponentLink(w http.ResponseWriter, r *http.Request) {
	if h.wsSvc == nil {
		http.Error(w, "workspace service not available", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	parentID := r.PathValue("id")
	childID := strings.TrimSpace(r.FormValue("component_id"))
	if childID == "" {
		writeFormError(w, "component_id is required")
		return
	}
	if _, err := h.wsSvc.Link(r.Context(), "add", parentID, childID, "component", ""); err != nil {
		writeFormError(w, err.Error())
		return
	}
	w.Header().Set("HX-Redirect", "/ui/workspaces/"+parentID)
	w.WriteHeader(http.StatusOK)
}

func (h *UIHandlers) handleComponentUnlink(w http.ResponseWriter, r *http.Request) {
	if h.wsSvc == nil {
		http.Error(w, "workspace service not available", http.StatusServiceUnavailable)
		return
	}
	parentID := r.PathValue("id")
	childID := r.PathValue("child_id")
	if _, err := h.wsSvc.Link(r.Context(), "remove", parentID, childID, "component", ""); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("HX-Redirect", "/ui/workspaces/"+parentID)
	w.WriteHeader(http.StatusOK)
}

// ── modal forms ───────────────────────────────────────────────────────────────

func (h *UIHandlers) handleWorkspaceNewForm(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(renderWorkspaceForm("", nil))
}

func (h *UIHandlers) handleWorkspaceEditForm(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var ws *workspace.Workspace
	if h.wsRepo != nil {
		ws, _ = h.wsRepo.FindByID(r.Context(), id)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(renderWorkspaceForm(id, ws))
}

func renderWorkspaceForm(id string, ws *workspace.Workspace) []byte {
	isEdit := ws != nil
	action := "/ui/api/workspaces"
	method := "POST"
	title := "New Workspace"
	if isEdit {
		action = "/ui/api/workspaces/" + id
		method = "PATCH"
		title = "Edit — " + ws.Name
	}

	name, dir, desc := "", "", ""
	if isEdit {
		name = ws.Name
		dir = ws.Directory
		desc = ws.Description
	}

	var buf bytes.Buffer
	buf.WriteString(`<div id="ws-modal" class="fixed inset-0 z-50 flex items-start justify-end">`)
	buf.WriteString(`<div class="w-full max-w-md h-full bg-white shadow-2xl border-l border-gray-200 overflow-y-auto p-6 space-y-4">`)
	buf.WriteString(`<div class="flex justify-between items-center"><h2 class="text-base font-semibold text-gray-900">` + template.HTMLEscapeString(title) + `</h2>`)
	buf.WriteString(`<button data-close-modal class="text-gray-400 hover:text-gray-600 text-xl leading-none">&times;</button></div>`)

	buf.WriteString(`<form hx-` + method + `="` + action + `" hx-target="#ws-form-result" hx-swap="innerHTML" class="space-y-3">`)

	if !isEdit {
		buf.WriteString(formField("ID", "id", "id", template.HTMLEscapeString(id), "WORKSPACE_ID", false))
	}
	buf.WriteString(formField("Name", "name", "name", template.HTMLEscapeString(name), "My Workspace", true))
	buf.WriteString(formField("Directory", "directory", "directory", template.HTMLEscapeString(dir), "/path/to/repo", !isEdit))
	buf.WriteString(formField("Description", "description", "description", template.HTMLEscapeString(desc), "Optional description", false))

	buf.WriteString(`<button type="submit" class="w-full py-2 bg-blue-600 text-white text-sm font-medium rounded hover:bg-blue-700">Save</button>`)
	buf.WriteString(`<div id="ws-form-result"></div>`)
	buf.WriteString(`</form></div></div>`)

	return buf.Bytes()
}

func formField(label, id, name, value, placeholder string, required bool) string {
	req := ""
	if required {
		req = " required"
	}
	return `<div><label for="` + id + `" class="block text-xs font-medium text-gray-700 mb-1">` + label + `</label>` +
		`<input type="text" id="` + id + `" name="` + name + `" value="` + value + `" placeholder="` + placeholder + `"` + req +
		` class="w-full border border-gray-300 rounded px-3 py-2 text-sm focus:outline-none focus:ring-2 focus:ring-blue-500"></div>`
}

func writeFormError(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusUnprocessableEntity)
	_, _ = w.Write([]byte(`<span class="text-red-600 text-sm">` + template.HTMLEscapeString(msg) + `</span>`))
}

// ── branches & diff ───────────────────────────────────────────────────────────

type branchesPartialData struct {
	WorkspaceID string
	Local       []string
	Remote      []string
}

func (h *UIHandlers) handleWorkspaceBranches(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if h.wsRepo == nil {
		http.NotFound(w, r)
		return
	}
	ws, err := h.wsRepo.FindByID(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	local, remote := gitstate.Branches(ws.Directory)
	data := branchesPartialData{WorkspaceID: id, Local: local, Remote: remote}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = h.tmpls["workspace_detail"].ExecuteTemplate(w, "ws-branches-partial", data)
}

type diffLine struct {
	Text string
	Add  bool
	Del  bool
	Hunk bool
	Meta bool
}

type diffPartialData struct {
	Lines []diffLine
	Error string
	Empty bool
}

func (h *UIHandlers) handleWorkspaceDiff(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	from := strings.TrimSpace(r.URL.Query().Get("from"))
	to := strings.TrimSpace(r.URL.Query().Get("to"))

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	if from == "" || to == "" {
		_ = h.tmpls["workspace_detail"].ExecuteTemplate(w, "ws-diff-partial",
			diffPartialData{Error: "from and to are required"})
		return
	}
	// guard: refs must be safe (no shell metacharacters)
	if !isSafeRef(from) || !isSafeRef(to) {
		_ = h.tmpls["workspace_detail"].ExecuteTemplate(w, "ws-diff-partial",
			diffPartialData{Error: "invalid ref name"})
		return
	}

	if h.wsRepo == nil {
		http.NotFound(w, r)
		return
	}
	ws, err := h.wsRepo.FindByID(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	gsLines, err := gitstate.Diff(ws.Directory, from, to)
	if err != nil {
		_ = h.tmpls["workspace_detail"].ExecuteTemplate(w, "ws-diff-partial",
			diffPartialData{Error: "git diff failed: " + err.Error()})
		return
	}
	if len(gsLines) == 0 {
		_ = h.tmpls["workspace_detail"].ExecuteTemplate(w, "ws-diff-partial",
			diffPartialData{Empty: true})
		return
	}

	lines := make([]diffLine, len(gsLines))
	for i, l := range gsLines {
		lines[i] = diffLine{Text: l.Text, Add: l.Add, Del: l.Del, Hunk: l.Hunk, Meta: l.Meta}
	}
	_ = h.tmpls["workspace_detail"].ExecuteTemplate(w, "ws-diff-partial",
		diffPartialData{Lines: lines})
}

// isSafeRef validates that a git ref contains only safe characters.
func isSafeRef(ref string) bool {
	for _, c := range ref {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '-' || c == '_' || c == '/' || c == '.') {
			return false
		}
	}
	return len(ref) > 0 && len(ref) <= 255
}

// splitTrimmed splits a comma-separated string into trimmed, non-empty parts.
func splitTrimmed(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
