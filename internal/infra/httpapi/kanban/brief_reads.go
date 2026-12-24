package kbhttp

// brief_reads.go — format=brief projections of the kanban and cardtask reads
// (CD-UKAR-RECEIPT-REFERENCE-CONTRACT). Full output stays in the handlers.

import (
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// cardBrief is the brief projection of kanban.card-get.
type cardBrief struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	Status         string `json:"status"`
	Priority       string `json:"priority"`
	Agent          string `json:"agent,omitempty"`
	SprintID       string `json:"sprint_id,omitempty"`
	EpicID         string `json:"epic_id,omitempty"`
	Rev            string `json:"rev"`
	Description    string `json:"description,omitempty"`
	DescriptionRef string `json:"description_ref,omitempty"`
	Criteria       string `json:"criteria"`
	CriteriaRef    string `json:"criteria_ref"`
}

// briefDescriptionChars is the longest description a card brief carries; the rest is behind description_ref.
const briefDescriptionChars = 240

// shortDescription cuts s at a rune boundary; cut reports that text was left out.
func shortDescription(s string) (out string, cut bool) {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= briefDescriptionChars {
		return s, false
	}
	return string(r[:briefDescriptionChars]) + "…", true
}

func toCardBrief(c kanban.Card, rev string) cardBrief {
	met := 0
	for _, cr := range c.Criteria {
		if cr.Met {
			met++
		}
	}
	desc, cut := shortDescription(c.Description)
	b := cardBrief{
		ID: c.ID, Title: c.Title, Status: string(c.Status), Priority: string(c.Priority), Agent: c.Agent,
		SprintID: c.SprintID, EpicID: c.EpicID, Rev: rev, Description: desc,
		Criteria:    strconv.Itoa(met) + "/" + strconv.Itoa(len(c.Criteria)),
		CriteriaRef: "ref:card:" + c.ID + ":criteria",
	}
	if cut {
		b.DescriptionRef = "ref:card:" + c.ID + ":description"
	}
	return b
}

// taskBrief is the brief projection of cardtask.get.
type taskBrief struct {
	ID          string `json:"id"`
	CardID      string `json:"card_id"`
	UnitName    string `json:"unit_name,omitempty"`
	Status      string `json:"status"`
	Rev         string `json:"rev"`
	ContractRef string `json:"contract_ref"`
	ReportRef   string `json:"report_ref,omitempty"`
}

func toTaskBrief(t domain.CardTask, rev string) taskBrief {
	b := taskBrief{ID: t.ID, CardID: t.CardID, UnitName: t.Contract.Unit.Name, Status: string(t.Status), Rev: rev, ContractRef: "ref:cardtask:" + t.ID + ":contract"}
	if t.ValidationReport != "" {
		b.ReportRef = "ref:cardtask:" + t.ID + ":report"
	}
	return b
}

// sprintBrief is the brief projection of kanban.sprint-get.
type sprintBrief struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Rev    string `json:"rev"`
}

// briefFormat resolves the format of a list read; receipt on a read means brief.
func briefFormat(w http.ResponseWriter, r *http.Request, bodyValue string) (brief, ok bool) {
	f, ok := readFormat(w, r, bodyValue, "")
	return f == shape.FormatBrief, ok
}

// readFormat resolves a read's format with the route's legacy values. receipt
// means brief; an if_rev without any format asks for brief.
func readFormat(w http.ResponseWriter, r *http.Request, bodyValue, ifRev string, legacy ...string) (shape.Format, bool) {
	f, err := shape.Resolve(r, bodyValue, legacy...)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	if f == shape.FormatReceipt || (ifRev != "" && bodyValue == "" && r.URL.Query().Get("format") == "") {
		f = shape.FormatBrief
	}
	return f, true
}

// revOrUnchanged returns v's rev, or answers {"unchanged":true} (done) when
// ifRev equals it. A rev failure is answered as an error (done).
func revOrUnchanged(w http.ResponseWriter, v any, ifRev string) (rev string, done bool) {
	rev, err := shape.Rev(v)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return "", true
	}
	if ifRev != "" && ifRev == rev {
		httputil.WriteJSON(w, http.StatusOK, shape.Unchanged{Unchanged: true, Rev: rev})
		return rev, true
	}
	return rev, false
}

// writePage pages rows and answers it, or answers 400 for a bad cursor.
func writePage(w http.ResponseWriter, rows []string, limit int, cursor string) {
	page, err := shape.Paginate(rows, limit, cursor)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, shape.ErrBadCursor) {
			status = http.StatusBadRequest
		}
		httputil.WriteError(w, status, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, page)
}

func cardRows(cards []kanban.Card) []string {
	rows := make([]string, len(cards))
	for i, c := range cards {
		rows[i] = shape.Row(c.ID, string(c.Status), c.Title)
	}
	return rows
}

func taskRows(tasks []domain.CardTask) []string {
	rows := make([]string, len(tasks))
	for i, t := range tasks {
		rows[i] = shape.Row(t.ID, string(t.Status), t.Contract.Unit.Name)
	}
	return rows
}

// sprintIsOpen is false for the terminal sprint states.
func sprintIsOpen(s kanban.Sprint) bool {
	return s.Status != kanban.SprintClosed && s.Status != kanban.SprintCancelled
}

// sprintRows filters by status and text, then puts the open sprints first.
func sprintRows(list []kanban.Sprint, status, q string) []string {
	q = strings.ToLower(q)
	kept := make([]kanban.Sprint, 0, len(list))
	for _, s := range list {
		if status != "" && string(s.Status) != status {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(s.ID+" "+s.Name), q) {
			continue
		}
		kept = append(kept, s)
	}
	sort.SliceStable(kept, func(i, j int) bool { return sprintIsOpen(kept[i]) && !sprintIsOpen(kept[j]) })
	rows := make([]string, len(kept))
	for i, s := range kept {
		rows[i] = shape.Row(s.ID, string(s.Status), s.Name)
	}
	return rows
}

// writeSprintListBrief answers sprint-list in brief: open sprints first, capped.
func (h *KanbanHandlers) writeSprintListBrief(w http.ResponseWriter, r *http.Request, req sprintListReq) {
	list, err := h.sprintsRepo(r).ListSprints(r.Context())
	if err != nil {
		httputil.WriteError(w, kanbanErr(err), err.Error())
		return
	}
	cursor := req.Cursor
	if cursor == "" && req.Offset > 0 {
		cursor = strconv.Itoa(req.Offset)
	}
	writePage(w, sprintRows(list, req.Status, req.Q), req.Limit, cursor)
}
