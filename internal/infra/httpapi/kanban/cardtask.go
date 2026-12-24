// Package kbhttp — CardTask HTTP handlers (CD-329, RF-15/16/17).
package kbhttp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// cardTaskStore is the narrow persistence port the handlers need.
type cardTaskStore interface {
	Save(ctx context.Context, t domain.CardTask) error
	Update(ctx context.Context, t domain.CardTask) error
	Get(ctx context.Context, taskID string) (domain.CardTask, error)
	ListByCard(ctx context.Context, cardID string) ([]domain.CardTask, error)
	Delete(ctx context.Context, taskID string) error
}

// CardTaskHandlers dispatches POST /tools/cardtask.* requests.
type CardTaskHandlers struct {
	repoFor        func(ws string) domain.CardTaskRepository
	bootWS         string
	clock          func() time.Time
	authorizer     WorkspaceAuthorizer
	canonicalWS    func(ctx context.Context, raw string) string
	cardsFactory   func(ws string) kanban.CardReader
	sprintsFactory func(ws string) kanban.SprintRepo
	onto           OntologyEmitter
}

// NewCardTaskHandlers constructs handlers backed by a per-workspace store factory
// (CD-741): card_tasks are workspace-scoped, so the repo is resolved per-request
// from the X-Ukar-Workspace header (falling back to bootWS).
func NewCardTaskHandlers(repoFor func(ws string) domain.CardTaskRepository, bootWS string) *CardTaskHandlers {
	return &CardTaskHandlers{repoFor: repoFor, bootWS: bootWS, clock: time.Now}
}

// WithOntology wires an optional ontology emitter for cardtask.create (CD-ONTO-06).
func (h *CardTaskHandlers) WithOntology(onto OntologyEmitter) *CardTaskHandlers {
	h.onto = onto
	return h
}

// WithAuthorizer wires the group authorizer (CD-ORCHOPS-B3) so cardtask.create may
// target a component workspace of the caller's group. A nil authorizer disables the
// gate (legacy: create only into the caller's own workspace).
func (h *CardTaskHandlers) WithAuthorizer(a WorkspaceAuthorizer) *CardTaskHandlers {
	h.authorizer = a
	return h
}

// WithCanonicalWS wires the case-insensitive workspace-id resolver
// (CD-UKAR-WS-ID-NORMALIZATION) so a mis-cased X-Ukar-Workspace header (roster
// alias, stale UKAR_WORKSPACE_ID env var) still resolves cardtask.list/get/
// move/update against the SAME per-workspace store as the canonically-cased
// id. nil disables resolution (raw header value is used as-is).
func (h *CardTaskHandlers) WithCanonicalWS(f func(ctx context.Context, raw string) string) *CardTaskHandlers {
	h.canonicalWS = f
	return h
}

// WithSprintGate wires the card/sprint lookup (CD-CARDTASK-SPRINT-FREEZE-GAP)
// so cardtask.create enforces the same CD-KANBAN-CREATION-GATE that
// cardtask.decompose already has: a cardtask created under an emergent card
// whose sprint is active must declare SatisfiesCriteria. Either factory left
// nil disables the extra check entirely (legacy behaviour: SatisfiesCriteria
// stays optional, as before this card).
func (h *CardTaskHandlers) WithSprintGate(cardsFactory func(ws string) kanban.CardReader, sprintsFactory func(ws string) kanban.SprintRepo) *CardTaskHandlers {
	h.cardsFactory = cardsFactory
	h.sprintsFactory = sprintsFactory
	return h
}

// actorWS returns the workspace bound to this request: the X-Ukar-Workspace header
// when present, else the boot-time default — resolved to its stored canonical
// casing so a mis-cased caller still hits the right per-workspace store.
func (h *CardTaskHandlers) actorWS(r *http.Request) string {
	ws := r.Header.Get("X-Ukar-Workspace")
	if ws == "" {
		ws = h.bootWS
	}
	if ws != "" && h.canonicalWS != nil {
		ws = h.canonicalWS(r.Context(), ws)
	}
	return ws
}

// store returns a cardTaskStore scoped to the request's effective workspace.
func (h *CardTaskHandlers) store(r *http.Request) cardTaskStore {
	return h.repoFor(h.actorWS(r))
}

// Register attaches all cardtask tool endpoints to mux.
func (h *CardTaskHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/cardtask.create", shape.Mutation(h.handleCreate, h.createReceipt))
	mux.HandleFunc("POST /tools/cardtask.get", h.handleGet)
	mux.HandleFunc("POST /tools/cardtask.list", h.handleList)
	mux.HandleFunc("POST /tools/cardtask.move", shape.Mutation(h.handleMove, h.taskReceipt))
	mux.HandleFunc("POST /tools/cardtask.update", shape.Mutation(h.handleUpdate, h.taskReceipt))
}

// ---------------------------------------------------------------------------
// Request/response types
// ---------------------------------------------------------------------------

// OntologyEmitter publishes planned ontology edges for a created CardTask.
type OntologyEmitter interface {
	EmitTaskOntology(ctx context.Context, workspaceID string, task domain.CardTask)
}

type ctContractReq struct {
	CardSummary        string   `json:"card_summary"`
	UnitType           string   `json:"unit_type"`
	UnitName           string   `json:"unit_name"`
	Preconditions      []string `json:"preconditions"`
	Postconditions     []string `json:"postconditions"`
	InvariantsRef      []string `json:"invariants_ref"`
	AcceptanceCriteria []string `json:"acceptance_criteria"`
	Dependencies       []string `json:"dependencies"`
	AllowedTools       []string `json:"allowed_tools"`
	SatisfiesCriteria  []int    `json:"satisfies_criteria"`
	ImplementsRules    []string `json:"implements_rules"`
	TargetsCapability  string   `json:"targets_capability"`
	AddressesProblems  []string `json:"addresses_problems"`
}

type ctCreateReq struct {
	ID          string        `json:"id"`
	CardID      string        `json:"card_id"`
	Contract    ctContractReq `json:"contract"`
	WorkspaceID string        `json:"workspace_id"`
}

type ctMoveReq struct {
	ID     string `json:"id"`
	To     string `json:"to"`
	Reason string `json:"reason,omitempty"` // mandatory when To == "discarded" (CD-CARDTASK-DISCARDED-STATE)
}

type ctUpdateReq struct {
	ID               string `json:"id"`
	WorktreePath     string `json:"worktree_path"`
	ValidationReport string `json:"validation_report"`
}

// ---------------------------------------------------------------------------
// Error mapping
// ---------------------------------------------------------------------------

func cardTaskErr(err error) int {
	switch {
	case errors.Is(err, domain.ErrNotFound),
		// kanban.ErrNotFound is returned when the card parent is not found in the
		// effective workspace (e.g. decompose/validate called with X-Ukar-Workspace
		// pointing to a workspace that doesn't own the card). Surface as 404 so
		// callers know the card doesn't exist in that workspace, not that something
		// blew up internally (CD-719).
		errors.Is(err, kanban.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrInvalidTransition),
		errors.Is(err, domain.ErrEmptyTaskID),
		errors.Is(err, domain.ErrEmptyCardID),
		errors.Is(err, domain.ErrEmptyCardSummary),
		errors.Is(err, domain.ErrEmptyUnit),
		errors.Is(err, domain.ErrInvalidUnitType),
		// A non-atomic unit_name or acceptance_criteria set is a
		// caller-fixable input shape problem, not a server failure — 422,
		// same bucket as the other TaskContract validation sentinels
		// (CD-CARDTASK-ATOMIC-CONTRACT).
		errors.Is(err, domain.ErrNonAtomicUnit),
		// Missing/invalid SatisfiesCriteria on an emergent card in an active
		// sprint is caller-fixable too — same bucket (CD-CARDTASK-SPRINT-FREEZE-GAP).
		errors.Is(err, domain.ErrMissingSatisfiesCriteria),
		// The doc of the card gives no usable list of deliveries: the caller fixes the doc
		// (CD-GROOMING-DET-DELIVERY-DECOMPOSE).
		errors.Is(err, domain.ErrNoDeliveries),
		errors.Is(err, domain.ErrPremiseCheckRequired),
		errors.Is(err, domain.ErrPremiseRecycled),
		errors.Is(err, domain.ErrMeasuredEvidenceRequired):
		return http.StatusUnprocessableEntity
	case errors.Is(err, domain.ErrNotAllValidated),
		errors.Is(err, domain.ErrConflictsUnresolved),
		// A duplicate task ID is a caller-resolvable collision (retry with
		// another ID or re-run decompose, which is idempotent) — 409, never
		// an opaque 500 (CD-CARDTASK-DECOMPOSE-500).
		errors.Is(err, domain.ErrDuplicate):
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

// ---------------------------------------------------------------------------
// Handlers
// ---------------------------------------------------------------------------

func (h *CardTaskHandlers) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req ctCreateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.CardID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and card_id are required")
		return
	}

	// Resolve the create TARGET workspace: the body's workspace_id when present,
	// else the caller's own workspace (compat). When the target differs from the
	// caller, the caller must be authorized to operate on it — orchestrator→component
	// within the same group (CD-ORCHOPS-B3, reusing the A1/B2 group Authorizer).
	actor := h.actorWS(r)
	target := strings.TrimSpace(req.WorkspaceID)
	if target == "" {
		target = actor
	} else if h.canonicalWS != nil {
		target = h.canonicalWS(r.Context(), target)
	}
	if h.authorizer != nil && !strings.EqualFold(target, actor) {
		// Fail-closed: a cross-workspace target requires a resolvable actor. A
		// request that reaches this handler without X-Ukar-Workspace and without
		// UKAR_WORKSPACE_ID (e.g. a raw HTTP call bypassing the MCP proxy) must
		// not be able to pick an arbitrary target unchecked.
		if actor == "" {
			httputil.WriteError(w, http.StatusForbidden, fmt.Sprintf("cannot authorize cardtask create into %q: caller workspace is not resolvable", target))
			return
		}
		ok, authErr := h.authorizer.IsAuthorized(r.Context(), actor, target)
		if authErr != nil {
			httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("authorization check failed: %v", authErr))
			return
		}
		if !ok {
			httputil.WriteError(w, http.StatusForbidden, fmt.Sprintf("workspace %q is not authorized to create cardtasks in %q (not in the same group)", actor, target))
			return
		}
	}

	// CD-CARDTASK-SPRINT-FREEZE-GAP: parity with cardtask.decompose's
	// CD-KANBAN-CREATION-GATE. Fails open (the check is simply skipped) when
	// either factory is unwired or the card lookup errors — a governance
	// side-lookup must never turn into an opaque 500 for a creation that
	// would otherwise have succeeded.
	if h.cardsFactory != nil && h.sprintsFactory != nil {
		if card, cardErr := h.cardsFactory(target).GetCard(r.Context(), req.CardID); cardErr == nil {
			if cardRequiresSatisfiesCriteria(r.Context(), h.sprintsFactory(target), card) &&
				!hasValidCriterionIndex(req.Contract.SatisfiesCriteria, len(card.Criteria)) {
				httputil.WriteError(w, cardTaskErr(domain.ErrMissingSatisfiesCriteria), domain.ErrMissingSatisfiesCriteria.Error())
				return
			}
		}
	}

	contract, err := domain.NewTaskContract(
		req.ID, req.CardID, req.Contract.CardSummary,
		domain.Unit{Type: domain.UnitType(req.Contract.UnitType), Name: req.Contract.UnitName},
		req.Contract.Preconditions, req.Contract.Postconditions, req.Contract.InvariantsRef,
		req.Contract.AcceptanceCriteria, req.Contract.Dependencies, req.Contract.AllowedTools,
		req.Contract.SatisfiesCriteria,
	)
	if err != nil {
		httputil.WriteError(w, cardTaskErr(err), err.Error())
		return
	}
	contract = contract.WithOntologyRefs(req.Contract.ImplementsRules, req.Contract.TargetsCapability, req.Contract.AddressesProblems)
	task, err := domain.NewCardTask(req.ID, contract, h.clock())
	if err != nil {
		httputil.WriteError(w, cardTaskErr(err), err.Error())
		return
	}
	if err := h.repoFor(target).Save(r.Context(), task); err != nil {
		httputil.WriteError(w, cardTaskErr(err), err.Error())
		return
	}
	if h.onto != nil {
		h.onto.EmitTaskOntology(r.Context(), target, task)
	}
	httputil.WriteJSON(w, http.StatusOK, task)
}

func (h *CardTaskHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     string `json:"id"`
		Format string `json:"format"`
		IfRev  string `json:"if_rev"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	format, ok := readFormat(w, r, req.Format, req.IfRev)
	if !ok {
		return
	}
	task, err := h.store(r).Get(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, cardTaskErr(err), err.Error())
		return
	}
	if req.IfRev != "" || format == shape.FormatBrief {
		rev, done := revOrUnchanged(w, task, req.IfRev)
		if done {
			return
		}
		if format == shape.FormatBrief {
			httputil.WriteJSON(w, http.StatusOK, toTaskBrief(task, rev))
			return
		}
	}
	httputil.WriteJSON(w, http.StatusOK, task)
}

// ctSummary is the slim projection returned by cardtask.list (CD-680). Full
// contract via cardtask.get. Lowercase JSON uniformizes casing (consumers
// guardrails.js + recipes read .status).
type ctSummary struct {
	ID       string `json:"id"`
	CardID   string `json:"card_id"`
	UnitName string `json:"unit_name,omitempty"`
	Status   string `json:"status"`
}

func (h *CardTaskHandlers) handleList(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CardID string `json:"card_id"`
		Format string `json:"format"`
		Limit  int    `json:"limit"`
		Cursor string `json:"cursor"`
	}
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.CardID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "card_id is required")
		return
	}
	brief, ok := briefFormat(w, r, req.Format)
	if !ok {
		return
	}
	tasks, err := h.store(r).ListByCard(r.Context(), req.CardID)
	if err != nil {
		httputil.WriteError(w, cardTaskErr(err), err.Error())
		return
	}
	if brief {
		writePage(w, taskRows(tasks), req.Limit, req.Cursor)
		return
	}
	out := make([]ctSummary, len(tasks))
	for i, t := range tasks {
		out[i] = ctSummary{ID: t.ID, CardID: t.CardID, UnitName: t.Contract.Unit.Name, Status: string(t.Status)}
	}
	httputil.WriteJSON(w, http.StatusOK, out)
}

func (h *CardTaskHandlers) handleMove(w http.ResponseWriter, r *http.Request) {
	var req ctMoveReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" || req.To == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id and to are required")
		return
	}
	task, err := h.store(r).Get(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, cardTaskErr(err), err.Error())
		return
	}
	next := domain.TaskStatus(req.To)
	if next == domain.StatusDiscarded {
		if err := task.Discard(req.Reason, h.clock()); err != nil {
			status := http.StatusUnprocessableEntity
			msg := "invalid FSM transition: " + string(task.Status) + " → " + req.To
			if errors.Is(err, domain.ErrEmptyDiscardReason) {
				status = http.StatusBadRequest
				msg = "reason is required to discard a cardtask"
			}
			httputil.WriteError(w, status, msg)
			return
		}
	} else {
		if err := task.Transition(next); err != nil {
			httputil.WriteError(w, http.StatusUnprocessableEntity,
				"invalid FSM transition: "+string(task.Status)+" → "+req.To)
			return
		}
		if next == domain.StatusDoing && task.StartedAt.IsZero() {
			task.StartedAt = h.clock()
		}
		if next == domain.StatusValidated {
			task.ValidatedAt = h.clock()
		}
	}

	if err := h.store(r).Update(r.Context(), task); err != nil {
		httputil.WriteError(w, cardTaskErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, task)
}

func (h *CardTaskHandlers) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var req ctUpdateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.ID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "id is required")
		return
	}
	task, err := h.store(r).Get(r.Context(), req.ID)
	if err != nil {
		httputil.WriteError(w, cardTaskErr(err), err.Error())
		return
	}
	if req.WorktreePath != "" {
		task.WorktreePath = req.WorktreePath
	}
	if req.ValidationReport != "" {
		task.ValidationReport = req.ValidationReport
	}
	if err := h.store(r).Update(r.Context(), task); err != nil {
		httputil.WriteError(w, cardTaskErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, task)
}
