// Package kbhttp — CardTask decompose handler + kanban CardReader adapter.
package kbhttp

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	ctapp "github.com/samuraisatoshi/ukar/internal/app/cardtask"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ---------------------------------------------------------------------------
// Adapter: kanban.CardReader → ctapp.CardReader
// ---------------------------------------------------------------------------

// kanbanCardAdapter adapts a kanban.CardReader to the ctapp.CardReader port
// needed by DecomposeService. Only the fields required for decomposition are
// projected — the full Card is never surfaced to a teammate.
type kanbanCardAdapter struct {
	r kanban.CardReader
	// sprints is optional: nil disables the RequireSatisfiesCriteria gate
	// (e.g. in tests that don't wire sprint lookups).
	sprints kanban.SprintRepo
}

func (a *kanbanCardAdapter) Summary(ctx context.Context, cardID string) (ctapp.CardSummary, error) {
	card, err := a.r.GetCard(ctx, cardID)
	if err != nil {
		return ctapp.CardSummary{}, err
	}
	ac := make([]string, 0, len(card.Criteria))
	for _, c := range card.Criteria {
		ac = append(ac, c.Description)
	}
	refs := card.OntologyRefs()
	hasOntoRefs := refs.ProblemRef != "" || refs.ObjectiveRef != "" || len(refs.RuleRefs) > 0 || len(refs.InvariantRefs) > 0
	capID := ""
	if hasOntoRefs && card.EpicID != "" {
		capID = "CAP-" + card.EpicID
	}
	return ctapp.CardSummary{
		ID:                       card.ID,
		Title:                    card.Title,
		Description:              card.Description,
		AcceptanceCriteria:       ac,
		ScopeDoc:                 card.ScopeDoc,
		RuleRefs:                 refs.RuleRefs,
		InvariantRefs:            refs.InvariantRefs,
		ProblemRef:               refs.ProblemRef,
		CapabilityID:             capID,
		RequireSatisfiesCriteria: a.requiresSatisfiesCriteria(ctx, card),
	}, nil
}

// requiresSatisfiesCriteria delegates to the shared cardRequiresSatisfiesCriteria
// (cardtask_sprint_gate.go, CD-CARDTASK-SPRINT-FREEZE-GAP).
func (a *kanbanCardAdapter) requiresSatisfiesCriteria(ctx context.Context, card kanban.Card) bool {
	return cardRequiresSatisfiesCriteria(ctx, a.sprints, card)
}

// ---------------------------------------------------------------------------
// CardTaskDecomposeHandlers
// ---------------------------------------------------------------------------

// CardTaskDecomposeHandlers exposes the RF-15 decompose endpoint.
// cardsFactory creates workspace-scoped CardReader instances per request so
// the card parent is resolved in the effective workspace (X-Ukar-Workspace header)
// rather than the boot-time singleton — fixing the 500 for cross-workspace cards
// (CD-719).
type CardTaskDecomposeHandlers struct {
	repoFor         func(workspaceID string) domain.CardTaskRepository
	cardsFactory    func(workspaceID string) kanban.CardReader
	sprintsFactory  func(workspaceID string) kanban.SprintRepo
	bootWorkspaceID string
	authorizer      WorkspaceAuthorizer
	canonicalWS     func(ctx context.Context, raw string) string
	cardPolicy      wsdomain.CardPolicySource
	docs            kbapp.DocTextReader
	docsFactory     func(workspaceID string) kbapp.DocTextReader
	onto            ctapp.OntologyEmitter
	ontoWF          kbapp.OntologyWorkflowPort
	metaFactory     func(workspaceID string) kanban.CardMetadataWriter
}

// WithOntologyWorkflow attaches automatic scope ontology derivation on decompose (ADR-018).
func (h *CardTaskDecomposeHandlers) WithOntologyWorkflow(wf kbapp.OntologyWorkflowPort, metaFactory func(string) kanban.CardMetadataWriter) *CardTaskDecomposeHandlers {
	h.ontoWF = wf
	h.metaFactory = metaFactory
	return h
}

// NewCardTaskDecomposeHandlers constructs handlers.
// cardsFactory must be non-nil and return a CardReader scoped to the given
// workspace ID. The legacy single-reader path is removed — every request
// resolves its CardReader from the effective workspace.
func NewCardTaskDecomposeHandlers(cardsFactory func(string) kanban.CardReader, repoFor func(string) domain.CardTaskRepository) *CardTaskDecomposeHandlers {
	return &CardTaskDecomposeHandlers{
		repoFor:         repoFor,
		cardsFactory:    cardsFactory,
		bootWorkspaceID: "",
	}
}

// WithAuthorizer wires the group authorizer (CD-ORCHOPS-B3) so cardtask.decompose may
// target a component workspace of the caller's group. A nil authorizer disables the
// gate (legacy: decompose only into the caller's own workspace).
func (h *CardTaskDecomposeHandlers) WithAuthorizer(a WorkspaceAuthorizer) *CardTaskDecomposeHandlers {
	h.authorizer = a
	return h
}

// WithSprints wires the sprint lookup (CD-KANBAN-CREATION-GATE) so decompose
// can require SatisfiesCriteria when the card is an emergent addition to an
// already-locked sprint. A nil/unset factory disables the extra gate — every
// unit's SatisfiesCriteria stays optional, as before this card.
func (h *CardTaskDecomposeHandlers) WithSprints(f func(workspaceID string) kanban.SprintRepo) *CardTaskDecomposeHandlers {
	h.sprintsFactory = f
	return h
}

// WithCanonicalWS wires the case-insensitive workspace-id resolver
// (CD-UKAR-WS-ID-NORMALIZATION): see CardTaskHandlers.WithCanonicalWS.
func (h *CardTaskDecomposeHandlers) WithCanonicalWS(f func(ctx context.Context, raw string) string) *CardTaskDecomposeHandlers {
	h.canonicalWS = f
	return h
}

// WithDeliveries wires the card policy and the doc reader (CD-GROOMING-DET-DELIVERY-DECOMPOSE). A workspace on card
// policy v2 gets one task for each delivery of the doc of the card, when the call has no units. With no policy source
// every workspace is on v1: the tasks come from the criteria, as before. A nil doc reader under v2 is an error that
// names the cause, never a silent fallback to the criteria.
func (h *CardTaskDecomposeHandlers) WithDeliveries(policy wsdomain.CardPolicySource, docs kbapp.DocTextReader) *CardTaskDecomposeHandlers {
	h.cardPolicy = policy
	h.docs = docs
	return h
}

// WithDeliveriesFactory wires card policy and a per-workspace DocTextReader factory
// so cardtask.decompose resolves the target workspace's own vault per request.
func (h *CardTaskDecomposeHandlers) WithDeliveriesFactory(policy wsdomain.CardPolicySource, docsFactory func(string) kbapp.DocTextReader) *CardTaskDecomposeHandlers {
	h.cardPolicy = policy
	h.docsFactory = docsFactory
	return h
}

// WithOntology wires an optional ontology emitter for decomposed tasks (CD-ONTO-06).
func (h *CardTaskDecomposeHandlers) WithOntology(onto ctapp.OntologyEmitter) *CardTaskDecomposeHandlers {
	h.onto = onto
	return h
}

// effectiveWS returns the workspace bound to this request: X-Ukar-Workspace
// header when present, else the boot-time default — resolved to its stored
// canonical casing (CD-UKAR-WS-ID-NORMALIZATION) so a mis-cased caller still
// hits the right per-workspace card/cardtask store.
func (h *CardTaskDecomposeHandlers) effectiveWS(r *http.Request) string {
	ws := r.Header.Get("X-Ukar-Workspace")
	if ws == "" {
		ws = h.bootWorkspaceID
	}
	if ws != "" && h.canonicalWS != nil {
		ws = h.canonicalWS(r.Context(), ws)
	}
	return ws
}

// Register attaches the decompose endpoint to mux.
func (h *CardTaskDecomposeHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/cardtask.decompose", shape.Mutation(h.handleDecompose, decomposeReceipt))
}

// ---------------------------------------------------------------------------
// Request/response
// ---------------------------------------------------------------------------

type ctUnitHintReq struct {
	Type              string   `json:"type"`
	Name              string   `json:"name"`
	Preconditions     []string `json:"preconditions"`
	Postconditions    []string `json:"postconditions"`
	AllowedTools      []string `json:"allowed_tools"`
	SatisfiesCriteria []int    `json:"satisfies_criteria"`
	InvariantsRef     []string `json:"invariants_ref"`
	ImplementsRules   []string `json:"implements_rules"`
	TargetsCapability string   `json:"targets_capability"`
	AddressesProblems []string `json:"addresses_problems"`
}

type ctDecomposeReq struct {
	CardID      string          `json:"card_id"`
	Units       []ctUnitHintReq `json:"units"`
	WorkspaceID string          `json:"workspace_id"`
}

func (h *CardTaskDecomposeHandlers) handleDecompose(w http.ResponseWriter, r *http.Request) {
	var req ctDecomposeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.CardID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "card_id is required")
		return
	}

	// Resolve the decompose TARGET workspace: the body's workspace_id when present,
	// else the caller's own workspace (compat). When the target differs from the
	// caller, the caller must be authorized to operate on it — orchestrator→component
	// within the same group (CD-ORCHOPS-B3, reusing the A1/B2 group Authorizer). Both
	// the card read and the cardtask writes resolve against the TARGET, not the actor.
	actor := h.effectiveWS(r)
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
			httputil.WriteError(w, http.StatusForbidden, fmt.Sprintf("cannot authorize cardtask decompose into %q: caller workspace is not resolvable", target))
			return
		}
		ok, authErr := h.authorizer.IsAuthorized(r.Context(), actor, target)
		if authErr != nil {
			httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("authorization check failed: %v", authErr))
			return
		}
		if !ok {
			httputil.WriteError(w, http.StatusForbidden, fmt.Sprintf("workspace %q is not authorized to decompose cardtasks in %q (not in the same group)", actor, target))
			return
		}
	}

	hints := make([]ctapp.UnitHint, 0, len(req.Units))
	for _, u := range req.Units {
		ut := domain.UnitType(u.Type)
		if u.Type != "" && !ut.Valid() {
			httputil.WriteError(w, http.StatusUnprocessableEntity,
				"unit.type must be aggregate, class, or interface — got: "+u.Type)
			return
		}
		if ut == "" {
			ut = domain.UnitClass
		}
		hints = append(hints, ctapp.UnitHint{
			Type:              ut,
			Name:              u.Name,
			Preconditions:     u.Preconditions,
			Postconditions:    u.Postconditions,
			AllowedTools:      u.AllowedTools,
			SatisfiesCriteria: u.SatisfiesCriteria,
			InvariantsRef:     u.InvariantsRef,
			ImplementsRules:   u.ImplementsRules,
			TargetsCapability: u.TargetsCapability,
			AddressesProblems: u.AddressesProblems,
		})
	}

	// Resolve card reader and cardtask repo in the resolved TARGET workspace (not
	// the boot singleton, not necessarily the actor) so that cards owned by
	// component workspaces are found correctly (CD-719, extended for cross-workspace
	// target by CD-ORCHOPS-B3).
	cards := h.cardsFactory(target)
	adapter := &kanbanCardAdapter{r: cards}
	if h.sprintsFactory != nil {
		adapter.sprints = h.sprintsFactory(target)
	}
	svc := ctapp.NewDecomposeService(adapter, h.repoFor(target)).WithOntology(target, h.onto)
	// Under card policy v2 a call with no units makes one task for each delivery of the doc of the card
	// (CD-GROOMING-DET-DELIVERY-DECOMPOSE). Under v1 the doc is not read and the tasks come from the criteria.
	if h.cardPolicy.Of(r.Context(), target) == wsdomain.CardPolicyV2 {
		docs := h.docs
		if h.docsFactory != nil {
			docs = h.docsFactory(target)
		}
		svc = svc.WithDeliveries(docDeliveries{docs: docs})
	}

	if h.ontoWF != nil {
		if card, gerr := cards.GetCard(r.Context(), req.CardID); gerr == nil {
			if impact, ierr := h.ontoWF.AnalyzeScopeImpact(r.Context(), target, card); ierr == nil {
				var meta kanban.CardMetadataWriter
				if h.metaFactory != nil {
					meta = h.metaFactory(target)
				}
				kbapp.PersistDerivedOntologyImpact(r.Context(), meta, &card, impact)
			}
		}
	}
	tasks, err := svc.Decompose(r.Context(), ctapp.DecomposeRequest{
		CardID: req.CardID,
		Units:  hints,
	})
	if err != nil {
		httputil.WriteError(w, cardTaskErr(err), err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, tasks)
}
