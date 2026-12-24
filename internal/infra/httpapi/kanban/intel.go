package kbhttp

import (
	"net/http"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanbanintel"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	infrainference "github.com/samuraisatoshi/ukar/internal/infra/inference"
)

// KanbanIntelDeps bundles every dependency KanbanIntelHandlers needs.
// Factories (CardsFactory, MetaFactory, SprintsFactory) are called per-request
// with the effective workspace resolved from X-Ukar-Workspace (CD-689/EP-066 W3),
// so grooming-validate / sprint-conflict-detect always operate in the caller's
// workspace rather than the boot-time singleton.
// Gates is workspace-agnostic (no WS column on gates table) — kept as singleton.
type KanbanIntelDeps struct {
	// WorkspaceID is the boot-time default workspace used as fallback when a
	// request does not supply X-Ukar-Workspace.
	WorkspaceID string
	// Gates is the boot-workspace gate repo, used as fallback when GatesFactory
	// is nil. Since CD-738 gates are workspace-scoped (kb_gates carries
	// workspace_id), so prefer GatesFactory for per-request resolution.
	Gates kanban.GateRepo
	// GatesFactory creates a workspace-scoped GateRepo on demand (CD-738).
	GatesFactory func(workspaceID string) kanban.GateRepo
	// CardTasks is the boot-workspace repo, fallback when CardTasksFactory is nil.
	CardTasks cardtaskdomain.CardTaskRepository
	// CardTasksFactory creates a workspace-scoped CardTaskRepository (CD-741).
	CardTasksFactory func(workspaceID string) cardtaskdomain.CardTaskRepository
	// CardsFactory creates a workspace-scoped CardReader on demand.
	CardsFactory func(workspaceID string) kanban.CardReader
	// MetaFactory creates a workspace-scoped CardMetadataWriter on demand.
	MetaFactory func(workspaceID string) kanban.CardMetadataWriter
	// SprintsFactory creates a workspace-scoped SprintRepo on demand.
	SprintsFactory func(workspaceID string) kanban.SprintRepo
	// VaultRAGPort is the optional vault similarity checker (opt-in; nil = skip).
	VaultRAGPort kbapp.VaultRAGPort
	// VaultRAGPortFactory creates a per-request workspace-scoped port (EP-080).
	VaultRAGPortFactory func(workspaceID string) kbapp.VaultRAGPort
	// Completer overrides the completer inference backend, bypassing the
	// OLLAMA_URL/claude-cli auto-detection below entirely. Nil (the only
	// value any production call site sets) preserves today's behavior.
	// Test seam: claudecli.Available() does exec.LookPath("claude"), which
	// finds the Claude Code binary itself on any machine running Claude Code
	// — including this very session — so tests asserting "no inference
	// configured" (503) cannot rely on the auto-detection actually landing
	// on noopCompleter (CD-KANBANINTEL-COMPLETER-TEST-SEAM).
	Completer inference.LocalInference
	// CardPolicy gives the card policy of a workspace (EP-GROOMING-DETERMINISM). Nil means v1 for every workspace:
	// the handlers keep the answers that they gave before the epic.
	CardPolicy wsdomain.CardPolicySource
	// DocReader reads the vault doc of a card for the STE check of grooming-validate under card policy v2
	// (CD-GROOMING-DET-STE-CHECK). Nil means the doc is not checked.
	DocReader kbapp.DocTextReader
	// DocReaderFactory builds a workspace-scoped DocTextReader per request.
	// When set, grooming-validate resolves the request workspace vault instead of DocReader.
	DocReaderFactory func(workspaceID string) kbapp.DocTextReader
}

// KanbanIntelHandlers dispatches kanban.auto-groom, kanban.fast-track,
// kanban.board-gc, kanban.grooming-validate, and kanban.sprint-conflict-detect.
// Ollama is optional: when OLLAMA_URL is absent the completer methods return an
// error which surfaces as HTTP 503 (not a panic).
// Dependencies that are workspace-scoped (cards, meta, sprints) are resolved
// per-request via factories keyed by the effective workspace (X-Ukar-Workspace
// header injected by the MCP proxy from the session cwd, CD-689).
type KanbanIntelHandlers struct {
	svc         *kanbanintel.KanbanIntelService
	Classifier  *kbapp.SddTlaClassifier
	antithesis  *kbapp.AntithesisService
	acEvaluator *kbapp.AcCompletenessEvaluator
	hintGen     *kbapp.TaskHintGenerator
	d           KanbanIntelDeps
}

// effectiveWS returns the workspace bound to this request: the X-Ukar-Workspace
// header (set by the MCP proxy from the session cwd, CD-689/EP-066 W3) when
// present, else the boot-time default.
func (h *KanbanIntelHandlers) effectiveWS(r *http.Request) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	return h.d.WorkspaceID
}

// docReaderFor returns a DocTextReader scoped to the effective workspace.
func (h *KanbanIntelHandlers) docReaderFor(r *http.Request) kbapp.DocTextReader {
	if h.d.DocReaderFactory != nil {
		return h.d.DocReaderFactory(h.effectiveWS(r))
	}
	return h.d.DocReader
}

// cardsFor returns a CardReader scoped to the effective workspace.
func (h *KanbanIntelHandlers) cardsFor(r *http.Request) kanban.CardReader {
	if h.d.CardsFactory != nil {
		return h.d.CardsFactory(h.effectiveWS(r))
	}
	return nil
}

// metaFor returns a CardMetadataWriter scoped to the effective workspace.
func (h *KanbanIntelHandlers) metaFor(r *http.Request) kanban.CardMetadataWriter {
	if h.d.MetaFactory != nil {
		return h.d.MetaFactory(h.effectiveWS(r))
	}
	return nil
}

// sprintsFor returns a SprintRepo scoped to the effective workspace.
func (h *KanbanIntelHandlers) sprintsFor(r *http.Request) kanban.SprintRepo {
	if h.d.SprintsFactory != nil {
		return h.d.SprintsFactory(h.effectiveWS(r))
	}
	return nil
}

// gatesFor returns a GateRepo scoped to the effective workspace (CD-738: gates
// are workspace-scoped). Falls back to the boot-workspace Gates when no factory.
func (h *KanbanIntelHandlers) gatesFor(r *http.Request) kanban.GateRepo {
	if h.d.GatesFactory != nil {
		return h.d.GatesFactory(h.effectiveWS(r))
	}
	return h.d.Gates
}

// cardTasksFor returns a CardTaskRepository scoped to the effective workspace
// (CD-741). Falls back to the boot-workspace CardTasks when no factory.
func (h *KanbanIntelHandlers) cardTasksFor(r *http.Request) cardtaskdomain.CardTaskRepository {
	if h.d.CardTasksFactory != nil {
		return h.d.CardTasksFactory(h.effectiveWS(r))
	}
	return h.d.CardTasks
}

// NewKanbanIntelHandlers constructs handlers with per-request workspace
// resolution via KanbanIntelDeps factories. Gates and CardTasks are
// workspace-agnostic and shared. If OLLAMA_URL is empty Ollama calls fail
// gracefully at request time.
func NewKanbanIntelHandlers(d KanbanIntelDeps) *KanbanIntelHandlers {
	var completer inference.LocalInference
	var reasoner inference.LocalInference
	if d.Completer != nil {
		completer = d.Completer
		reasoner = d.Completer
	} else {
		// OLLAMA_URL → claude-cli → noop fallback, shared with every other
		// composition root that needs local inference (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY).
		completer = infrainference.SelectCompleter()
		reasoner = infrainference.SelectReasoner()
	}

	// The Classifier ports.Meta is a construction-time fallback only. The handler
	// passes the per-request workspace meta explicitly (CD-722), so ports.Meta is
	// only used when the caller does not supply one (e.g. future direct calls).
	var bootMeta kanban.CardMetadataWriter
	if d.MetaFactory != nil && d.WorkspaceID != "" {
		bootMeta = d.MetaFactory(d.WorkspaceID)
	}
	classifier := kbapp.NewSddTlaClassifier(kbapp.SddTlaClassifierPorts{
		Inference: reasoner,
		Meta:      bootMeta,
	})
	return &KanbanIntelHandlers{
		svc:         kanbanintel.NewKanbanIntelService(completer),
		Classifier:  classifier,
		antithesis:  kbapp.NewAntithesisService(reasoner),
		acEvaluator: kbapp.NewAcCompletenessEvaluator(),
		hintGen:     kbapp.NewTaskHintGenerator(completer),
		d:           d,
	}
}

// NewKanbanIntelHandlersWithClassifier is a test seam that allows injecting a
// custom inference engine into the SddTlaClassifier. This avoids real Ollama
// calls in unit tests (CD-722). Production code must use NewKanbanIntelHandlers.
// The same injected reasoner backs AntithesisService — every existing fixture
// using this seam (fakeClassifierInference) reports all-"none" dimensions, so
// the antithesis gate's trigger condition never fires against it (CD-GROOMING-ANTITHESIS-GATE).
func NewKanbanIntelHandlersWithClassifier(d KanbanIntelDeps, reasoner inference.LocalInference) *KanbanIntelHandlers {
	var completer inference.LocalInference
	if d.Completer != nil {
		completer = d.Completer
	} else {
		completer = infrainference.SelectCompleter()
	}
	var bootMeta kanban.CardMetadataWriter
	if d.MetaFactory != nil && d.WorkspaceID != "" {
		bootMeta = d.MetaFactory(d.WorkspaceID)
	}
	classifier := kbapp.NewSddTlaClassifier(kbapp.SddTlaClassifierPorts{
		Inference: reasoner,
		Meta:      bootMeta,
	})
	return &KanbanIntelHandlers{
		svc:         kanbanintel.NewKanbanIntelService(completer),
		Classifier:  classifier,
		antithesis:  kbapp.NewAntithesisService(reasoner),
		acEvaluator: kbapp.NewAcCompletenessEvaluator(),
		hintGen:     kbapp.NewTaskHintGenerator(completer),
		d:           d,
	}
}

// Register attaches the four kanban intelligence endpoints to mux.
func (h *KanbanIntelHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/kanban.auto-groom", h.handleAutoGroom)
	mux.HandleFunc("POST /tools/kanban.fast-track", h.handleFastTrack)
	mux.HandleFunc("POST /tools/kanban.board-gc", h.handleBoardGc)
	mux.HandleFunc("POST /tools/kanban.grooming-validate", h.handleGroomingValidate)
	mux.HandleFunc("POST /tools/kanban.sprint-conflict-detect", h.handleSprintConflictDetect)
}

type kanbanAutoGroomReq struct {
	CardID            string `json:"card_id,omitempty"`
	Title             string `json:"title"`
	Description       string `json:"description"`
	EpicContext       string `json:"epic_context"`
	OllamaModel       string `json:"ollama_model"`
	ElicitedDecisions string `json:"elicited_decisions,omitempty"`
}

type kanbanFastTrackReq struct {
	Title       string `json:"title"`
	EpicID      string `json:"epic_id"`
	Priority    string `json:"priority"`
	OllamaModel string `json:"ollama_model"`
}

type kanbanBoardGcReq struct {
	CardIDs []string `json:"card_ids"`
	DryRun  bool     `json:"dry_run"`
}

func (h *KanbanIntelHandlers) handleAutoGroom(w http.ResponseWriter, r *http.Request) {
	var req kanbanAutoGroomReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Title == "" {
		httputil.WriteError(w, http.StatusBadRequest, "title is required")
		return
	}
	// Refuse to run when a blocking sdd-tla gate exists for the card.
	// Fail-closed: if ListGatesByPhase errors we cannot confirm gate state →
	// return 500 rather than silently skipping the guard.
	if g := h.gatesFor(r); req.CardID != "" && g != nil {
		gates, err := g.ListGatesByPhase(r.Context(), req.CardID, "ready")
		if err != nil {
			httputil.WriteError(w, http.StatusInternalServerError,
				"auto-groom: gate check failed: "+err.Error())
			return
		}
		for _, g := range gates {
			if g.Name == "sdd-tla" && g.Blocks() {
				httputil.WriteError(w, http.StatusUnprocessableEntity,
					"auto-groom blocked: sdd-tla gate pending for card "+req.CardID+
						" — produce and validate TLA+ spec first")
				return
			}
		}
	}
	result, err := h.svc.AutoGroom(r.Context(), req.Title, req.Description, req.EpicContext, req.OllamaModel, req.ElicitedDecisions)
	if err != nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "ollama unavailable: "+err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *KanbanIntelHandlers) handleFastTrack(w http.ResponseWriter, r *http.Request) {
	var req kanbanFastTrackReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Title == "" {
		httputil.WriteError(w, http.StatusBadRequest, "title is required")
		return
	}
	result, err := h.svc.FastTrack(r.Context(), req.Title, req.EpicID, req.Priority, req.OllamaModel)
	if err != nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "ollama unavailable: "+err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}

func (h *KanbanIntelHandlers) handleBoardGc(w http.ResponseWriter, r *http.Request) {
	var req kanbanBoardGcReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	result := h.svc.BoardGc(req.CardIDs, req.DryRun)
	httputil.WriteJSON(w, http.StatusOK, result)
}

type sprintConflictReq struct {
	SprintID  string `json:"sprint_id"`
	NewDemand string `json:"new_demand"`
}

func (h *KanbanIntelHandlers) handleSprintConflictDetect(w http.ResponseWriter, r *http.Request) {
	var req sprintConflictReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.SprintID == "" || req.NewDemand == "" {
		httputil.WriteError(w, http.StatusBadRequest, "sprint_id and new_demand are required")
		return
	}
	// Resolve sprint repo per-request (workspace-scoped, CD-689).
	sprints := h.sprintsFor(r)
	sprintGoal := req.SprintID
	if sprints != nil {
		sp, err := sprints.GetSprint(r.Context(), req.SprintID)
		if err != nil {
			httputil.WriteError(w, http.StatusNotFound, "sprint not found: "+err.Error())
			return
		}
		sprintGoal = sp.Goal
	}
	result, err := h.svc.ConflictDetect(r.Context(), sprintGoal, req.NewDemand)
	if err != nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "conflict-detect: "+err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, result)
}
