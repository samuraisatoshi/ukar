package kbhttp

// receipts.go — receipt builders for the kanban and cardtask mutations
// (CD-UKAR-RECEIPT-REFERENCE-CONTRACT). Each reads the stored object back by id.

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
)

// rcIDs are the identifiers a receipt builder takes from a request body.
type rcIDs struct {
	ID          string `json:"id"`
	CardID      string `json:"card_id"`
	WorkspaceID string `json:"workspace_id"`
	Phase       string `json:"phase"`
	Name        string `json:"name"`
}

func decodeIDs(body []byte) (rcIDs, error) {
	var ids rcIDs
	if err := json.Unmarshal(body, &ids); err != nil {
		return rcIDs{}, fmt.Errorf("decode receipt ids: %w", err)
	}
	return ids, nil
}

// cardRev, taskRev and sprintRev hash the whole stored object (shape.Rev).
func cardRev(c kanban.Card) (string, error)     { return shape.Rev(c) }
func taskRev(t domain.CardTask) (string, error) { return shape.Rev(t) }
func sprintRev(s kanban.Sprint) (string, error) { return shape.Rev(s) }

// cardReceipt reads the card after a card write, in the same workspace as the
// write: card handlers write through cardSvcFor(body workspace_id), as authorized.
func (h *KanbanHandlers) cardReceipt(r *http.Request, body, _ []byte) (shape.Receipt, error) {
	ids, err := decodeIDs(body)
	if err != nil {
		return shape.Receipt{}, err
	}
	return h.cardStateReceipt(r, ids.WorkspaceID, ids.ID, ids.ID, "")
}

// cardStateReceipt reads card cardID; status "" means the card's own status.
func (h *KanbanHandlers) cardStateReceipt(r *http.Request, ws, cardID, receiptID, status string) (shape.Receipt, error) {
	c, err := h.cardsReaderForReq(r, ws).GetCard(r.Context(), cardID)
	if err != nil {
		return shape.Receipt{ID: receiptID, Status: status}, fmt.Errorf("read card %s: %w", cardID, err)
	}
	if status == "" {
		status = string(c.Status)
	}
	rev, err := cardRev(c)
	if err != nil {
		return shape.Receipt{ID: receiptID, Status: status}, fmt.Errorf("card %s: %w", cardID, err)
	}
	return shape.Receipt{OK: true, ID: receiptID, Status: status, Rev: rev}, nil
}

// assignSprintReceipt keeps one governance signal: align, only when the core warned.
func (h *KanbanHandlers) assignSprintReceipt(r *http.Request, body, full []byte) (shape.Receipt, error) {
	rc, err := h.cardReceipt(r, body, full)
	var resp cardAssignSprintResp
	if jerr := json.Unmarshal(full, &resp); jerr != nil {
		return rc, fmt.Errorf("decode assign-sprint answer: %w", jerr)
	}
	if resp.AlignmentWarning != "" {
		align := math.Round(resp.AlignmentScore*100) / 100
		rc.Align = &align
	}
	return rc, err
}

// gateReceipt answers a gate write with the gate key, its new status and the card rev.
// Gates are stored outside the card object: the card rev does not change on a gate write.
func (h *KanbanHandlers) gateReceipt(status kanban.GateStatus) shape.Builder {
	return func(r *http.Request, body, _ []byte) (shape.Receipt, error) {
		ids, err := decodeIDs(body)
		if err != nil {
			return shape.Receipt{}, err
		}
		key := ids.CardID + ":" + ids.Phase + ":" + ids.Name
		// The gate handler writes in the header workspace; the read-back uses it too.
		return h.cardStateReceipt(r, "", ids.CardID, key, string(status))
	}
}

// sprintReceipt reads the sprint named by the body's id after a lifecycle write.
// Sprint writes use the header workspace only, so the read-back does too.
func (h *KanbanHandlers) sprintReceipt(r *http.Request, body, _ []byte) (shape.Receipt, error) {
	ids, err := decodeIDs(body)
	if err != nil {
		return shape.Receipt{}, err
	}
	sp, err := h.sprintsRepo(r).GetSprint(r.Context(), ids.ID)
	if err != nil {
		return shape.Receipt{ID: ids.ID}, fmt.Errorf("read sprint %s: %w", ids.ID, err)
	}
	rev, err := sprintRev(sp)
	if err != nil {
		return shape.Receipt{ID: sp.ID, Status: string(sp.Status)}, fmt.Errorf("sprint %s: %w", sp.ID, err)
	}
	return shape.Receipt{OK: true, ID: sp.ID, Status: string(sp.Status), Rev: rev}, nil
}

// storedTaskReceipt reads a cardtask back from the store it was written to.
func storedTaskReceipt(r *http.Request, store cardTaskStore, id, ref string) (shape.Receipt, error) {
	task, err := store.Get(r.Context(), id)
	if err != nil {
		return shape.Receipt{ID: id, ReportRef: ref}, fmt.Errorf("read cardtask %s: %w", id, err)
	}
	rev, err := taskRev(task)
	if err != nil {
		return shape.Receipt{ID: id, Status: string(task.Status), ReportRef: ref}, fmt.Errorf("cardtask %s: %w", id, err)
	}
	return shape.Receipt{OK: true, ID: task.ID, Status: string(task.Status), Rev: rev, ReportRef: ref}, nil
}

// taskReceipt serves cardtask move/update: they write in the header workspace
// (h.store), so the read-back never follows a body workspace_id.
func (h *CardTaskHandlers) taskReceipt(r *http.Request, body, _ []byte) (shape.Receipt, error) {
	ids, err := decodeIDs(body)
	if err != nil {
		return shape.Receipt{}, err
	}
	return storedTaskReceipt(r, h.store(r), ids.ID, "")
}

// createReceipt serves cardtask.create: the handler writes in the body's
// workspace_id after its own group authorization, so the read-back uses it.
func (h *CardTaskHandlers) createReceipt(r *http.Request, body, _ []byte) (shape.Receipt, error) {
	ids, err := decodeIDs(body)
	if err != nil {
		return shape.Receipt{}, err
	}
	ws := strings.TrimSpace(ids.WorkspaceID)
	if ws == "" {
		ws = h.actorWS(r)
	} else if h.canonicalWS != nil {
		ws = h.canonicalWS(r.Context(), ws)
	}
	return storedTaskReceipt(r, h.repoFor(ws), ids.ID, "")
}

// reportRef is the reference to a stored validation report (resolver: another cardtask).
func reportRef(taskID string) string { return "ref:cardtask:" + taskID + ":report" }

// validateReceipt reads the task back; the report stays in the store, the receipt has its ref.
func (h *CardTaskValidateHandlers) validateReceipt(r *http.Request, body, _ []byte) (shape.Receipt, error) {
	ids, err := decodeIDs(body)
	if err != nil {
		return shape.Receipt{}, err
	}
	return storedTaskReceipt(r, h.repoFor(h.effectiveWS(r)), ids.ID, reportRef(ids.ID))
}

// integrateReceipt reads the integrate answer: card id and task count (no single rev).
func integrateReceipt(_ *http.Request, _, full []byte) (shape.Receipt, error) {
	var res struct {
		CardID    string `json:"card_id"`
		TaskCount int    `json:"task_count"`
	}
	if err := json.Unmarshal(full, &res); err != nil {
		return shape.Receipt{}, fmt.Errorf("decode integrate answer: %w", err)
	}
	return shape.Receipt{OK: true, ID: res.CardID, Status: string(domain.StatusIntegrated), N: shape.Count(res.TaskCount)}, nil
}

// receiptTask is the part of a CardTask JSON the decompose receipt needs.
type receiptTask struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// decomposeReceipt lists the created tasks compactly: card id once, then suffixes.
func decomposeReceipt(_ *http.Request, body, full []byte) (shape.Receipt, error) {
	ids, err := decodeIDs(body)
	if err != nil {
		return shape.Receipt{}, err
	}
	var tasks []receiptTask
	if err := json.Unmarshal(full, &tasks); err != nil {
		return shape.Receipt{}, fmt.Errorf("decode decompose answer: %w", err)
	}
	return compactTaskList(ids.CardID, tasks), nil
}

func compactTaskList(cardID string, tasks []receiptTask) shape.Receipt {
	rc := shape.Receipt{OK: true, ID: cardID, N: shape.Count(len(tasks))}
	prefix := cardID + "-"
	short := cardID != ""
	for _, t := range tasks {
		short = short && strings.HasPrefix(t.ID, prefix)
	}
	status := ""
	for i, t := range tasks {
		if i == 0 {
			status = t.Status
		} else if t.Status != status {
			status = ""
		}
		id := t.ID
		if short {
			id = strings.TrimPrefix(t.ID, prefix)
		}
		rc.IDs = append(rc.IDs, id)
	}
	rc.Status = status
	// Over budget: drop trailing ids; n keeps the real count.
	for len(rc.IDs) > 0 && rc.Size() > shape.MaxReceiptChars {
		rc.IDs = rc.IDs[:len(rc.IDs)-1]
	}
	return rc
}
