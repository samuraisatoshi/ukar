package webui

import (
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)


// boardColumn groups cards for one kanban status column.
type boardColumn struct {
	Status kanban.CardStatus
	Label  string
	Cards  []kanban.Card
}

// kanbanPageData is the template context for /ui/kanban.
type kanbanPageData struct {
	Columns     []boardColumn
	Sprint      string
	Epic        string
	IncludeDone bool
	Workspaces  []*workspace.Workspace
	WorkspaceID string
	ActiveTab   string
	Selected    *kanban.Card
	LastUpdated string         // "15:04:05" — set on every partial render
	Sprints     []kanban.Sprint // populated for the sprint select filter
}


// allColumns defines display order for the board.
var allColumns = []struct {
	status kanban.CardStatus
	label  string
}{
	{kanban.StatusBacklog, "Backlog"},
	{kanban.StatusGrooming, "Grooming"},
	{kanban.StatusReady, "Ready"},
	{kanban.StatusDoing, "Doing"},
	{kanban.StatusReview, "Review"},
	{kanban.StatusTested, "Tested"},
	{kanban.StatusDone, "Done"},
}

func (h *UIHandlers) handleKanbanBoard(w http.ResponseWriter, r *http.Request) {
	sprint := r.URL.Query().Get("sprint")
	epic := r.URL.Query().Get("epic")
	includeDone := r.URL.Query().Get("done") == "1"
	wsID := r.URL.Query().Get("workspace")

	data := kanbanPageData{Sprint: sprint, Epic: epic, IncludeDone: includeDone, WorkspaceID: wsID, LastUpdated: time.Now().Format("15:04:05")}

	// populate sprint list for the select filter
	if h.sprintRepo != nil {
		if sprintList, err := h.sprintRepo.ListSprints(r.Context()); err == nil {
			data.Sprints = sprintList
			// pre-select active sprint when no filter is set
			if sprint == "" {
				for _, s := range sprintList {
					if s.Status == kanban.SprintActive {
						data.Sprint = s.ID
						break
					}
				}
			}
		}
	}

	// populate workspace list for the selector dropdown
	if h.wsRepo != nil {
		if wsList, err := h.wsRepo.List(r.Context(), ""); err == nil {
			data.Workspaces = wsList
		}
	}

	// resolve the active card reader: factory-scoped if workspace requested, else default
	reader := h.cardReader
	if wsID != "" && h.cardReaderFactory != nil {
		reader = h.cardReaderFactory(wsID)
	}

	if reader != nil {
		cards, err := reader.ListCards(r.Context(), kanban.CardFilter{
			SprintID:    sprint,
			EpicID:      epic,
			IncludeDone: includeDone,
		})
		if err != nil {
			http.Error(w, "failed to list cards", http.StatusInternalServerError)
			return
		}

		// bucket cards by status
		byStatus := make(map[kanban.CardStatus][]kanban.Card, len(allColumns))
		for _, c := range cards {
			byStatus[c.Status] = append(byStatus[c.Status], c)
		}
		for _, col := range allColumns {
			if col.status == kanban.StatusDone && !includeDone {
				continue
			}
			data.Columns = append(data.Columns, boardColumn{
				Status: col.status,
				Label:  col.label,
				Cards:  byStatus[col.status],
			})
		}
	} else {
		for _, col := range allColumns {
			if col.status == kanban.StatusDone && !includeDone {
				continue
			}
			data.Columns = append(data.Columns, boardColumn{Status: col.status, Label: col.label})
		}
	}

	h.render(w, "kanban", "Kanban", data)
}

func (h *UIHandlers) handleKanbanCardModal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if h.cardReader == nil || id == "" {
		http.NotFound(w, r)
		return
	}
	card, err := h.cardReader.GetCard(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = h.tmpls["kanban"].ExecuteTemplate(w, "card-modal", pageData{
		Page: "kanban",
		Data: card,
	})
}

// handleKanbanBoardPartial returns the board columns as an htmx partial.
// Accepts workspace, sprint, epic, done query params for filter-preserving auto-refresh.
func (h *UIHandlers) handleKanbanBoardPartial(w http.ResponseWriter, r *http.Request) {
	wsID := r.URL.Query().Get("workspace")
	sprint := r.URL.Query().Get("sprint")
	epic := r.URL.Query().Get("epic")
	includeDone := r.URL.Query().Get("done") == "1"
	data := kanbanPageData{
		WorkspaceID: wsID,
		Sprint:      sprint,
		Epic:        epic,
		IncludeDone: includeDone,
		ActiveTab:   "board",
		LastUpdated: time.Now().Format("15:04:05"),
	}

	reader := h.cardReader
	if wsID != "" && h.cardReaderFactory != nil {
		reader = h.cardReaderFactory(wsID)
	}
	if reader != nil {
		cards, err := reader.ListCards(r.Context(), kanban.CardFilter{
			SprintID:    sprint,
			EpicID:      epic,
			IncludeDone: includeDone,
		})
		if err == nil {
			byStatus := make(map[kanban.CardStatus][]kanban.Card)
			for _, c := range cards {
				byStatus[c.Status] = append(byStatus[c.Status], c)
			}
			for _, col := range allColumns {
				if col.status == kanban.StatusDone && !includeDone {
					continue
				}
				data.Columns = append(data.Columns, boardColumn{
					Status: col.status, Label: col.label, Cards: byStatus[col.status],
				})
			}
		}
	} else {
		for _, col := range allColumns {
			if col.status == kanban.StatusDone && !includeDone {
				continue
			}
			data.Columns = append(data.Columns, boardColumn{Status: col.status, Label: col.label})
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = h.tmpls["kanban"].ExecuteTemplate(w, "kanban-board-partial", pageData{
		Page: "kanban",
		Data: data,
	})
}

// handleCardTasksPartial returns the task list for a card as an htmx partial.
func (h *UIHandlers) handleCardTasksPartial(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if h.taskStore == nil || id == "" {
		_ = h.tmpls["kanban"].ExecuteTemplate(w, "card-tasks-partial", nil)
		return
	}
	tasks, err := h.taskStore.ListByCard(r.Context(), id)
	if err != nil {
		_ = h.tmpls["kanban"].ExecuteTemplate(w, "card-tasks-partial", nil)
		return
	}
	_ = h.tmpls["kanban"].ExecuteTemplate(w, "card-tasks-partial", tasks)
}

// handleKanbanEpicsPartial returns the epics grid as an htmx partial.
func (h *UIHandlers) handleKanbanEpicsPartial(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if h.epicRepo == nil {
		_ = h.tmpls["kanban"].ExecuteTemplate(w, "kanban-epics-partial", nil)
		return
	}
	epics, err := h.epicRepo.ListEpics(r.Context())
	if err != nil {
		http.Error(w, "failed to list epics", http.StatusInternalServerError)
		return
	}
	_ = h.tmpls["kanban"].ExecuteTemplate(w, "kanban-epics-partial", epics)
}

// handleKanbanSprintsPartial returns the sprints table as an htmx partial.
func (h *UIHandlers) handleKanbanSprintsPartial(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if h.sprintRepo == nil {
		_ = h.tmpls["kanban"].ExecuteTemplate(w, "kanban-sprints-partial", nil)
		return
	}
	sprints, err := h.sprintRepo.ListSprints(r.Context())
	if err != nil {
		http.Error(w, "failed to list sprints", http.StatusInternalServerError)
		return
	}
	_ = h.tmpls["kanban"].ExecuteTemplate(w, "kanban-sprints-partial", sprints)
}

// handleKanbanRoadmapPartial returns the roadmap timeline as an htmx partial.
func (h *UIHandlers) handleKanbanRoadmapPartial(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if h.roadmapSvc == nil {
		_ = h.tmpls["kanban"].ExecuteTemplate(w, "kanban-roadmap-partial", nil)
		return
	}
	wsID := r.URL.Query().Get("workspace")
	if wsID == "" {
		wsID = h.workspaceID
	}
	view, err := h.roadmapSvc.View(r.Context(), wsID)
	if err != nil {
		http.Error(w, "failed to load roadmap", http.StatusInternalServerError)
		return
	}
	_ = h.tmpls["kanban"].ExecuteTemplate(w, "kanban-roadmap-partial", view)
}

// handleCardStatusPatch moves a card to a new status column via HTMX PATCH.
// On success: 200 + HX-Trigger: boardRefresh (empty body → modal closes).
// On bad status: 400 + HTML error fragment visible in the modal.
func (h *UIHandlers) handleCardStatusPatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if h.cardWriter == nil || id == "" {
		http.Error(w, "card writer unavailable", http.StatusInternalServerError)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form data", http.StatusBadRequest)
		return
	}
	toStr := r.FormValue("status")
	to := kanban.CardStatus(toStr)
	if !to.Valid() {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, `<p class="move-error">Status inválido: %s</p>`, html.EscapeString(toStr))
		return
	}
	if err := h.cardWriter.MoveCard(r.Context(), id, to); err != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, `<p class="move-error">Erro ao mover: %s</p>`, html.EscapeString(err.Error()))
		return
	}
	w.Header().Set("HX-Trigger", "boardRefresh")
	w.WriteHeader(http.StatusOK)
}

// handleNewCardForm returns the inline card creation form for a column.
// If cancel=1 is set, returns empty HTML to clear the container.
func (h *UIHandlers) handleNewCardForm(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("cancel") == "1" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		return
	}
	status := r.URL.Query().Get("status")
	if !kanban.CardStatus(status).Valid() {
		status = string(kanban.StatusBacklog)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = h.tmpls["kanban"].ExecuteTemplate(w, "kanban-new-card-form", map[string]string{
		"Status": status, "Error": "",
	})
}

// handleCardCreate creates a new card from the inline form and triggers a board refresh.
func (h *UIHandlers) handleCardCreate(w http.ResponseWriter, r *http.Request) {
	if h.cardWriter == nil {
		http.Error(w, "card writer unavailable", http.StatusInternalServerError)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form data", http.StatusBadRequest)
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	status := r.FormValue("status")
	if !kanban.CardStatus(status).Valid() {
		status = string(kanban.StatusBacklog)
	}
	if title == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = h.tmpls["kanban"].ExecuteTemplate(w, "kanban-new-card-form", map[string]string{
			"Status": status, "Error": "Título é obrigatório",
		})
		return
	}
	priority := kanban.Priority(r.FormValue("priority"))
	if !priority.Valid() {
		priority = kanban.PriorityMedium
	}
	id, err := h.cardWriter.GenerateCardID(r.Context())
	if err != nil {
		http.Error(w, "failed to generate card ID", http.StatusInternalServerError)
		return
	}
	wsID := h.workspaceID
	if ws := r.URL.Query().Get("workspace"); ws != "" {
		wsID = ws
	}
	if err := h.cardWriter.SaveCard(r.Context(), kanban.Card{
		ID: id, WorkspaceID: wsID, Title: title,
		Description: r.FormValue("description"),
		Status:      kanban.CardStatus(status),
		Priority:    priority,
	}); err != nil {
		http.Error(w, "failed to create card", http.StatusInternalServerError)
		return
	}
	w.Header().Set("HX-Trigger", "boardRefresh")
	w.WriteHeader(http.StatusCreated)
}

// handleSprintsSelect returns <option> HTML fragments for the sprint select filter.
// Accepts ?selected=<sprint_id> to mark the pre-selected option.
func (h *UIHandlers) handleSprintsSelect(w http.ResponseWriter, r *http.Request) {
	selected := r.URL.Query().Get("selected")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if h.sprintRepo == nil {
		return
	}
	sprints, err := h.sprintRepo.ListSprints(r.Context())
	if err != nil {
		return
	}
	// auto-select active sprint if no selection provided
	if selected == "" {
		for _, s := range sprints {
			if s.Status == kanban.SprintActive {
				selected = s.ID
				break
			}
		}
	}
	fmt.Fprintf(w, `<option value="">Todos os sprints</option>`)
	for _, s := range sprints {
		sel := ""
		if s.ID == selected {
			sel = ` selected`
		}
		fmt.Fprintf(w, "<option value=%q%s>%s</option>\n",
			s.ID, sel, html.EscapeString(s.Name))
	}
}
