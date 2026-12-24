// Package webui serves the Ukar management UI from the ukar-core binary.
// Routes are under /ui/* and do not conflict with /tools/* or /health.
package webui

import (
	"context"
	"encoding/json"
	"html/template"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"time"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	apprd "github.com/samuraisatoshi/ukar/internal/app/roadmap"
	"github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/jackc/pgx/v5/pgxpool"
)


// pageData is the common template context passed to base.html.
type pageData struct {
	Title string
	Page  string
	Data  any
}

// serviceStatus represents one service card on the dashboard.
type serviceStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"` // "ok" | "warn" | "down"
	Detail string `json:"detail,omitempty"`
}

// healthSummary is the JSON payload for GET /ui/api/health-summary.
type healthSummary struct {
	Services       []serviceStatus `json:"services"`
	WorkspaceCount int             `json:"workspace_count"`
}

// taskLister is the read-only subset of cardtask.CardTaskRepository needed by the UI.
type taskLister interface {
	ListByCard(ctx context.Context, cardID string) ([]cardtask.CardTask, error)
}

// UIHandlers wires the /ui/* sub-tree to mux.
type UIHandlers struct {
	tmpls             map[string]*template.Template
	pool              *pgxpool.Pool
	ollamaURL         string
	configYAML        string

	wsRepo            workspace.WorkspaceRepository
	wsDepRepo         workspace.WorkspaceDepRepository
	wsSvc             *appworkspace.WorkspaceService
	cardReader        kanban.CardReader
	cardReaderFactory kanban.CardReaderFactory
	cardWriter        kanban.CardWriter
	epicRepo          kanban.EpicRepo
	sprintRepo        kanban.SprintRepo
	roadmapSvc        *apprd.RoadmapViewService
	taskStore         taskLister
	workspaceID       string
}


// tmplFuncs are shared template helper functions.
var tmplFuncs = template.FuncMap{
	"inc": func(i int) int { return i + 1 },
	"dec": func(i int) int { return i - 1 },
	"allStatuses": func() []kanban.CardStatus {
		return []kanban.CardStatus{
			kanban.StatusBacklog, kanban.StatusGrooming, kanban.StatusReady,
			kanban.StatusDoing, kanban.StatusReview, kanban.StatusTested, kanban.StatusDone,
		}
	},
	"countMet": func(criteria []kanban.Criterion) int {
		n := 0
		for _, c := range criteria {
			if c.Met {
				n++
			}
		}
		return n
	},
	"fmtTime": func(t *time.Time) string {
		if t == nil {
			return "—"
		}
		return t.Format("2006-01-02 15:04")
	},
}

// mustPageTmpl parses base + page-specific template into an isolated set.
func mustPageTmpl(page string) *template.Template {
	return template.Must(
		template.New("base.html").Funcs(tmplFuncs).ParseFS(templateFS,
			"templates/base.html",
			"templates/"+page+".html",
		))
}

// UIHandlersConfig holds all optional dependencies for NewUIHandlers.
type UIHandlersConfig struct {
	EpicRepo    kanban.EpicRepo
	SprintRepo  kanban.SprintRepo
	RoadmapSvc  *apprd.RoadmapViewService
	TaskStore   taskLister
	WorkspaceID string
	CardWriter  kanban.CardWriter
}

// NewUIHandlers parses embedded templates and returns a ready handler set.
func NewUIHandlers(
	pool *pgxpool.Pool,
	ollamaURL string,
	wsRepo workspace.WorkspaceRepository,
	wsDepRepo workspace.WorkspaceDepRepository,
	wsSvc *appworkspace.WorkspaceService,
	cardReader kanban.CardReader,
	configYAML string,
	factory kanban.CardReaderFactory,
	cfg UIHandlersConfig,
) *UIHandlers {
	return &UIHandlers{
		pool:              pool,
		ollamaURL:         ollamaURL,
		configYAML:        configYAML,

		wsDepRepo:         wsDepRepo,
		wsSvc:             wsSvc,
		cardReader:        cardReader,
		cardReaderFactory: factory,
		cardWriter:        cfg.CardWriter,
		epicRepo:          cfg.EpicRepo,
		sprintRepo:        cfg.SprintRepo,
		roadmapSvc:        cfg.RoadmapSvc,
		taskStore:         cfg.TaskStore,
		workspaceID:       cfg.WorkspaceID,
		tmpls: map[string]*template.Template{
			"dashboard":        mustPageTmpl("dashboard"),
			"workspaces":       mustPageTmpl("workspaces"),
			"workspace_detail": mustPageTmpl("workspace_detail"),
			"kanban":           mustPageTmpl("kanban"),
			"ado-sync":         mustPageTmpl("ado_sync"),
		},
	}
}


// Register attaches all /ui/* routes to mux.
func (h *UIHandlers) Register(mux *http.ServeMux) {
	assetSub, _ := fs.Sub(AssetFS, "assets")
	mux.Handle("GET /ui/assets/", http.StripPrefix("/ui/assets/", http.FileServerFS(assetSub)))

	mux.Handle("GET /ui/", http.RedirectHandler("/ui/dashboard", http.StatusFound))
	mux.HandleFunc("GET /ui/dashboard",       h.withSecHeaders(h.handleDashboard))
	mux.HandleFunc("GET /ui/workspaces",      h.withSecHeaders(h.handleWorkspaceList))
	mux.HandleFunc("GET /ui/workspaces/{id}", h.withSecHeaders(h.handleWorkspaceDetail))
	mux.HandleFunc("GET /ui/kanban",          h.withSecHeaders(h.handleKanbanBoard))
	mux.HandleFunc("GET /ui/ado-sync",        h.withSecHeaders(h.handleADOSyncPage))

	// Kanban API partials
	mux.HandleFunc("GET /ui/api/kanban/cards/{id}",             h.withSecHeaders(h.handleKanbanCardModal))
	mux.HandleFunc("PATCH /ui/api/kanban/cards/{id}/status",    h.withSecHeaders(h.handleCardStatusPatch))
	mux.HandleFunc("GET /ui/api/kanban/cards/{id}/tasks",       h.withSecHeaders(h.handleCardTasksPartial))
	mux.HandleFunc("GET /ui/api/kanban/sprints-select",     h.withSecHeaders(h.handleSprintsSelect))
	mux.HandleFunc("GET /ui/api/kanban/new-card-form",     h.withSecHeaders(h.handleNewCardForm))
	mux.HandleFunc("POST /ui/api/kanban/cards",            h.withSecHeaders(h.handleCardCreate))
	mux.HandleFunc("GET /ui/api/kanban/board",            h.withSecHeaders(h.handleKanbanBoardPartial))
	mux.HandleFunc("GET /ui/api/kanban/epics",            h.withSecHeaders(h.handleKanbanEpicsPartial))
	mux.HandleFunc("GET /ui/api/kanban/sprints",          h.withSecHeaders(h.handleKanbanSprintsPartial))
	mux.HandleFunc("GET /ui/api/kanban/roadmap",          h.withSecHeaders(h.handleKanbanRoadmapPartial))

	// Workspace API
	mux.HandleFunc("PATCH /ui/api/workspaces/{id}",                        h.withSecHeaders(h.handleWorkspacePatch))
	mux.HandleFunc("POST /ui/api/workspaces",                              h.withSecHeaders(h.handleWorkspaceCreate))
	mux.HandleFunc("DELETE /ui/api/workspaces/{id}",                       h.withSecHeaders(h.handleWorkspaceDelete))
	mux.HandleFunc("GET /ui/api/workspaces/tree",                          h.withSecHeaders(h.handleWorkspaceTree))
	mux.HandleFunc("GET /ui/api/workspaces/new-form",                      h.withSecHeaders(h.handleWorkspaceNewForm))
	mux.HandleFunc("GET /ui/api/workspaces/{id}/edit-form",                h.withSecHeaders(h.handleWorkspaceEditForm))
	mux.HandleFunc("POST /ui/api/workspaces/{id}/components",              h.withSecHeaders(h.handleComponentLink))
	mux.HandleFunc("DELETE /ui/api/workspaces/{id}/components/{child_id}", h.withSecHeaders(h.handleComponentUnlink))
	mux.HandleFunc("GET /ui/api/workspaces/{id}/branches",                 h.withSecHeaders(h.handleWorkspaceBranches))
	mux.HandleFunc("GET /ui/api/workspaces/{id}/diff",                     h.withSecHeaders(h.handleWorkspaceDiff))

	mux.HandleFunc("GET /ui/api/health-summary",         h.withSecHeaders(h.handleHealthSummaryJSON))
	mux.HandleFunc("GET /ui/api/health-summary-partial", h.withSecHeaders(h.handleHealthPartial))

	// CD-325: PTY terminal viewer with xterm.js
	newPTYUIHandlers().Register(mux)

	// Serve the bundled HTML guides under /web/guides/. Without this call the guide handler existed and passed its
	// own tests but was never connected, so every guide address fell through to the SPA's catch-all below and
	// returned the console shell (CD-WEBUI-GUIDES-NOT-MOUNTED).
	registerGuides(mux)

	// Serve the compiled Lit SPA under /web/ (root redirects there).
	registerSPA(mux)

}


// withSecHeaders wraps a handler to add OWASP A05 security headers.
func (h *UIHandlers) withSecHeaders(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self' https://cdn.tailwindcss.com; "+
				"script-src 'self' https://cdn.tailwindcss.com; "+
				"style-src 'self' 'unsafe-inline' https://cdn.tailwindcss.com https://fonts.googleapis.com; "+
				"font-src 'self' https://fonts.gstatic.com")

		next(w, r)
	}
}

func (h *UIHandlers) render(w http.ResponseWriter, page, title string, data any) {
	tmpl, ok := h.tmpls[page]
	if !ok {
		tmpl = template.Must(template.New("base.html").Funcs(tmplFuncs).ParseFS(templateFS, "templates/base.html"))
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, "base.html", pageData{
		Title: title,
		Page:  page,
		Data:  data,
	}); err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
	}
}

// ── health helpers ────────────────────────────────────────────────────────────

func (h *UIHandlers) buildHealthSummary(ctx context.Context) healthSummary {
	ctx2s, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	// postgres ping
	pgStatus := serviceStatus{Name: "Postgres"}
	if h.pool == nil {
		pgStatus.Status = "warn"
		pgStatus.Detail = "no pool"
	} else if err := h.pool.Ping(ctx2s); err != nil {
		pgStatus.Status = "down"
	} else {
		pgStatus.Status = "ok"
	}

	// ollama ping
	ollamaStatus := serviceStatus{Name: "Ollama"}
	if h.ollamaURL == "" {
		ollamaStatus.Status = "warn"
		ollamaStatus.Detail = "OLLAMA_URL not set"
	} else {
		reqCtx, reqCancel := context.WithTimeout(ctx, 2*time.Second)
		defer reqCancel()
		req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, h.ollamaURL+"/api/tags", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode >= 500 {
			ollamaStatus.Status = "down"
		} else {
			ollamaStatus.Status = "ok"
			resp.Body.Close()
		}
	}

	// workspace count via pool
	var wsCnt int
	if h.pool != nil {
		_ = h.pool.QueryRow(ctx2s, "SELECT COUNT(*) FROM workspaces").Scan(&wsCnt)
	}

	services := []serviceStatus{{Name: "ukar-core", Status: "ok"}, pgStatus, ollamaStatus}
	magURL := strings.TrimRight(strings.TrimSpace(os.Getenv("MAGNITUDE_URL")), "/")
	if magURL == "" && strings.EqualFold(strings.TrimSpace(os.Getenv("UKAR_AI_PROVIDER")), "magnitude") {
		magURL = "http://127.0.0.1:10100/inference/v1"
	}
	if magURL != "" {
		magStatus := serviceStatus{Name: "Magnitude"}
		magCtx, magCancel := context.WithTimeout(ctx, 2*time.Second)
		defer magCancel()
		req, _ := http.NewRequestWithContext(magCtx, http.MethodGet, magURL+"/models", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode >= 500 {
			magStatus.Status = "down"
		} else {
			magStatus.Status = "ok"
			resp.Body.Close()
		}
		services = append(services, magStatus)
	}

	return healthSummary{
		Services:       services,
		WorkspaceCount: wsCnt,
	}
}

// ── page handlers ─────────────────────────────────────────────────────────────

func (h *UIHandlers) handleDashboard(w http.ResponseWriter, r *http.Request) {
	summary := h.buildHealthSummary(r.Context())
	h.render(w, "dashboard", "Dashboard", summary)
}

func (h *UIHandlers) handleHealthSummaryJSON(w http.ResponseWriter, r *http.Request) {
	summary := h.buildHealthSummary(r.Context())
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(summary)
}

func (h *UIHandlers) handleHealthPartial(w http.ResponseWriter, r *http.Request) {
	summary := h.buildHealthSummary(r.Context())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := h.tmpls["dashboard"].ExecuteTemplate(w, "health-cards", pageData{
		Page: "dashboard",
		Data: summary,
	}); err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
	}
}



