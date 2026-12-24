package kbhttp

import (
	"net/http"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanbanintel"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"log/slog"
)

type groomingValidateReq struct {
	CardID string `json:"card_id"`
}

type groomingValidateResp struct {
	CardID            string                      `json:"card_id"`
	Groomed           bool                        `json:"groomed"`
	SddTlaEval        kanban.SddTlaEval           `json:"sdd_tla_eval"`
	ComplexityProfile kanban.ComplexityProfile    `json:"complexity_profile"`
	AcCompleteness    kanban.AcCompletenessResult `json:"ac_completeness"`
	// Signals is the deterministic L0 backbone verdict (EP-078 W2).
	Signals kanban.GroomingSignals `json:"signals"`
	// Advisory carries non-blocking L1 (LLM) / policy notes (EP-078 W2).
	Advisory       []string          `json:"advisory,omitempty"`
	SuggestedTasks []kanban.TaskHint `json:"suggested_tasks"`
	GateCreated    bool              `json:"gate_created"`
	Confidence     float64           `json:"confidence"`
	VerifyIssues   []string          `json:"verify_issues,omitempty"`
	Blocked        bool              `json:"blocked"`
	// Antithesis carries the adversarial second-opinion verdict when the
	// antithesis-reviewed gate was triggered (CD-GROOMING-ANTITHESIS-GATE).
	// Nil when the card's complexity profile did not trigger the pass.
	Antithesis *kbapp.AntithesisVerdict `json:"antithesis,omitempty"`
	// Shape, SplitRequired and Orders are sent only under card policy v2 (CD-GROOMING-CARD-SHAPE-ORDERS,
	// CD-GROOMING-DET-BRIEF-ORDERS, EP-GROOMING-DETERMINISM). Under v1 they are absent, as they were before the epic.
	// Shape is the size of the card next to the limits.
	Shape *kanban.CardShape `json:"shape,omitempty"`
	// SplitRequired is true when the count of criteria or of cardtasks is over its limit: the card is an epic.
	// A long description or a long criterion has an order too, but it is not an epic. Blocked is true when
	// Orders is not empty.
	SplitRequired *bool `json:"split_required,omitempty"`
	// Orders has one sentence for each limit that is over. It is sent only when SplitRequired is true.
	Orders []string `json:"orders,omitempty"`
}

// withShape adds the shape fields of a verdict to the answer. It is used only under card policy v2.
func (a groomingValidateResp) withShape(v kanban.CardShapeVerdict) groomingValidateResp {
	shape, split := v.Shape, v.SplitRequired
	a.Shape, a.SplitRequired, a.Orders = &shape, &split, v.Orders
	return a
}

// cardPolicy is the card policy of the workspace of the request. With no policy source it is v1.
func (h *KanbanIntelHandlers) cardPolicy(r *http.Request) wsdomain.CardPolicy {
	return h.d.CardPolicy.Of(r.Context(), h.effectiveWS(r))
}

// handleGroomingValidate runs the canonical sdd-tla-check step during grooming:
// classifies the card via SddTlaClassifier and, when requires_sdd_tla=true,
// creates a blocking "sdd-tla" gate on the "ready" phase. The gate prevents the
// card from entering ready until a TLA+ spec is produced and model-checked.
// Deps (cards, meta) are resolved per-request via factories keyed by the
// effective workspace (X-Ukar-Workspace header, CD-689).
func (h *KanbanIntelHandlers) handleGroomingValidate(w http.ResponseWriter, r *http.Request) {
	var req groomingValidateReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.CardID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "card_id is required")
		return
	}
	cards := h.cardsFor(r)
	gates := h.gatesFor(r)
	if cards == nil || gates == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "grooming-validate: card reader and gate repo not configured")
		return
	}
	card, err := cards.GetCard(r.Context(), req.CardID)
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, "card not found: "+err.Error())
		return
	}
	// EP-067: a card with no cardtasks cannot complete grooming (decompose
	// first). EP-078 W2: the same cardtasks feed the deterministic SDD/TLA
	// signals, so fetch once here and reuse. On a list error we proceed with no
	// tasks (matching the prior behaviour: only an empty successful list blocks).
	var tasks []cardtaskdomain.CardTask
	tasksListed := false
	if ct := h.cardTasksFor(r); ct != nil {
		if ts, terr := ct.ListByCard(r.Context(), req.CardID); terr == nil {
			tasks, tasksListed = ts, true
		}
	}
	// CD-GROOMING-CARD-SHAPE-ORDERS, CD-GROOMING-DET-BRIEF-ORDERS: under card policy v2 the deterministic shape
	// check runs before any model call and before the decompose answer, so a card over a limit gets its orders
	// at once. A long card makes the model layers slow, and the call can end with HTTP 504. The AC result is not
	// evaluated here: the orders block the card first. Under v1 (EP-GROOMING-DETERMINISM) there is no
	// shape check and no shape field: the answers are the ones of the workspaces that run the previous format.
	v2 := h.cardPolicy(r) == wsdomain.CardPolicyV2
	var shape kanban.CardShapeVerdict
	var steAdvisory []string
	if v2 {
		shape = kanban.EvaluateCardShape(card, activeTaskCount(tasks))
		// CD-GROOMING-DET-CARD-SUFFICIENCY: the orders for a card that is not sufficient come after the shape orders.
		shape.Orders = append(shape.Orders, kanban.SufficiencyOrders(card)...)
		// CD-GROOMING-DET-DOC-CHECK: the orders for the shape of the vault doc come after the sufficiency orders.
		// CD-GROOMING-DET-STE-CHECK: the STE orders come last. The passive voice notes never block: they go to advisory.
		checks := h.reviewDoc(r.Context(), h.docReaderFor(r), card)
		shape.Orders = append(shape.Orders, checks.DocOrders...)
		shape.Orders = append(shape.Orders, checks.STE.Orders...)
		steAdvisory = append(checks.Notes, checks.STE.Notes...)
		// CD-GROOMING-DET-DELIVERY-DECOMPOSE: the notes about the deliveries and the cardtasks come last. They need the
		// list of tasks: with no list every delivery would get a false note. A doc that is not found has no deliveries,
		// so it gives no note. The notes never block the card.
		if tasksListed {
			steAdvisory = append(steAdvisory, kanban.DeliveryNotes(checks.Deliveries, deliveryTasks(tasks))...)
		}
	}
	withShape := func(a groomingValidateResp) groomingValidateResp {
		if !v2 {
			return a
		}
		return a.withShape(shape)
	}
	if v2 && shape.HasOrders() {
		httputil.WriteJSON(w, http.StatusOK, withShape(groomingValidateResp{
			CardID:         card.ID,
			Groomed:        false,
			Blocked:        true,
			Advisory:       steAdvisory,
			AcCompleteness: kanban.AcCompletenessResult{Score: 1, Passed: true},
		}))
		return
	}
	if tasksListed && len(tasks) == 0 {
		httputil.WriteJSON(w, http.StatusOK, withShape(groomingValidateResp{
			CardID:   card.ID,
			Groomed:  false,
			Blocked:  true,
			Advisory: steAdvisory,
			SuggestedTasks: []kanban.TaskHint{{
				Name:      "decompose_card_tasks",
				Type:      "class",
				Rationale: "Use cardtask_decompose to break this card into atomic tasks before grooming can complete.",
			}},
			AcCompleteness: kanban.AcCompletenessResult{Score: 1, Passed: true},
		}))
		return
	}
	// Pass the per-request workspace meta so the classifier persists the SDD-TLA
	// eval in the caller's workspace, not the boot workspace (CD-722).
	eval, err := h.Classifier.Classify(r.Context(), card, h.metaFor(r))
	if err != nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "sdd-tla classify: "+err.Error())
		return
	}
	// EP-078 W2/W3: deterministic L0 backbone — SDD-completeness + TLA-required
	// derived from the card + its cardtasks with no LLM involvement. The LLM
	// (eval) is demoted to advisory below.
	sigInput := kbapp.DeriveGroomingSignalInput(card, tasks)
	signals := kanban.EvaluateGroomingSignals(sigInput)
	advisory := steAdvisory // nil under v1, so the v1 answer has no new field

	// EP-078 W3: the AC bar follows the deterministic signal, not the volatile
	// LLM complexity profile — min_required is the floor, bumped only when the
	// state space is non-deterministic. This removes the last LLM-derived
	// non-determinism from the gate (CD-773).
	acResult := h.acEvaluator.Evaluate(card, kanban.DeterministicACProfile(sigInput.HasNondeterministicStateSpace))

	gateCreated := false
	if !acResult.Passed {
		msg := "AC completeness gate failed"
		if len(acResult.Issues) > 0 {
			msg = acResult.Issues[0]
		}
		if g, gerr := kanban.NewGate(card.ID, "grooming", "ac-completeness", msg, true, nil); gerr == nil {
			if serr := gates.SaveGate(r.Context(), g); serr == nil {
				gateCreated = true
			}
		}
	}
	// EP-078 W2: TLA-required is decided by the deterministic backbone (L0), not
	// the LLM. eval.Requires is demoted to an advisory signal.
	if signals.TlaRequired {
		if g, gerr := kanban.NewGate(card.ID, "grooming", "sdd-tla",
			"TLA+/TLC required (deterministic L0): invariants × non-deterministic state space", true, nil); gerr == nil {
			if serr := gates.SaveGate(r.Context(), g); serr == nil {
				gateCreated = true
			}
		}
	}
	if eval.Requires && !signals.TlaRequired {
		advisory = append(advisory,
			"advisory(L1): LLM flagged TLA but the deterministic policy does not require it — not blocking")
	}
	if !signals.SddComplete {
		advisory = append(advisory, signals.Reasons...)
	}

	// CD-GROOMING-ANTITHESIS-GATE: adversarial second opinion, blind to eval/
	// signals above (sees only the card's own title/description/AC). Triggers
	// at a lower bar than sdd-tla — medium+ dimension, not just high — since the
	// pass is cheap enough to run more often. Gate is created whenever
	// triggered, mirroring sdd-tla's unconditional-on-trigger pattern: the
	// review itself is the requirement, independent of what it finds.
	var antithesisVerdict *kbapp.AntithesisVerdict
	antithesisTriggered := signals.TlaRequired || eval.ComplexityProfile.AnyMediumPlusDimension()
	if antithesisTriggered {
		verdict, aerr := h.antithesis.Attack(r.Context(), card)
		switch {
		case aerr != nil:
			advisory = append(advisory, "advisory(L1): antithesis transport error: "+aerr.Error()+" — not blocking")
		case verdict.ParseFailed:
			antithesisVerdict = &verdict
			advisory = append(advisory, "advisory(L1): antithesis verdict unparseable — not blocking")
		default:
			antithesisVerdict = &verdict
			if verdict.Refuted {
				advisory = append(advisory, verdict.Findings...)
			}
		}
		if g, gerr := kanban.NewGate(card.ID, "grooming", "antithesis-reviewed",
			"adversarial second opinion required (deterministic L0): complexity profile medium+", true, nil); gerr == nil {
			if serr := gates.SaveGate(r.Context(), g); serr == nil {
				gateCreated = true
			}
		}
	}

	// CD-GRILL-ME-GATE: human design elicitation required for the same
	// eligibility bar as antithesis-reviewed (deterministic, already-calibrated
	// threshold — reused rather than inventing a second, untested heuristic).
	// Fast-track cards never reach this handler (kanban_fast-track skips
	// grooming-validate entirely), so no separate exemption check is needed
	// here. Unlike antithesis-reviewed, this gate runs no LLM call — there is
	// no verdict to compute, only a human evidence requirement enforced later
	// at kanban_gate-pass time via auditGroomingOverride (lifecycle.go),
	// exactly like every other grooming-phase gate.
	grillMeEligible := signals.TlaRequired || eval.ComplexityProfile.AnyMediumPlusDimension()
	if grillMeEligible {
		if g, gerr := kanban.NewGate(card.ID, "grooming", "grill-me-reviewed",
			"human design elicitation required (deterministic L0): complexity profile medium+ — run /grill-me-ukar or justify not-applicable", true, nil); gerr == nil {
			if serr := gates.SaveGate(r.Context(), g); serr == nil {
				gateCreated = true
			}
		}
	}

	// EP-076/W2: meta-cognitive verify — score confidence over logic/facts/
	// completeness/bias of the groomed spec; block (gate) when confidence is low.
	crit := make([]string, 0, len(card.Criteria))
	for _, c := range card.Criteria {
		crit = append(crit, c.Description)
	}
	verdict, verr := h.svc.VerifyGrooming(r.Context(), card.Title, card.Description, crit)
	if verr != nil {
		// CD-775: transport errors are advisory, not blocking — same treatment as
		// ParseFailed. A broken LLM channel must not hard-fail the grooming path.
		advisory = append(advisory, "advisory(L1): grooming verify transport error: "+verr.Error()+" — not blocking")
		verdict = &kanbanintel.GroomingVerdict{ParseFailed: true}
	}
	// CD-775: a parse/transport failure of the verify LLM is NOT a low-confidence
	// signal — it is surfaced as advisory, never blocking. Only a parsed verdict
	// below the threshold creates the grooming-confidence gate.
	if verdict.ParseFailed {
		advisory = append(advisory,
			"advisory(L1): grooming verify response unparseable — confidence not scored, not blocking")
	}
	lowConfidence := verdict.Blocks()
	if lowConfidence {
		msg := "grooming confidence below threshold"
		if len(verdict.Issues) > 0 {
			msg = verdict.Issues[0]
		}
		if g, gerr := kanban.NewGate(card.ID, "grooming", "grooming-confidence", msg, true, nil); gerr == nil {
			if serr := gates.SaveGate(r.Context(), g); serr == nil {
				gateCreated = true
			}
		}
	}

	// CD-840: vault-similarity gate — blocks grooming on near-duplicate scope docs.
	vaultBlocked := false
	if vaultPort := h.vaultPortFor(r); vaultPort != nil {
		if vg, adv, verr := kbapp.CheckVaultSimilarity(r.Context(), card, vaultPort); verr != nil {
			advisory = append(advisory, "advisory(vault): "+verr.Error())
		} else if vg != nil {
			if serr := gates.SaveGate(r.Context(), *vg); serr == nil {
				gateCreated = true
			} else {
				slog.WarnContext(r.Context(), "vault-similarity gate not persisted", "card_id", card.ID, "err", serr)
			}
			vaultBlocked = true
		} else if adv != "" {
			advisory = append(advisory, adv)
		}
	}

	// Use per-request meta (workspace-scoped) for persistence.
	persistGroomingProfile(r.Context(), h.metaFor(r), card.ID, eval.ComplexityProfile, acResult)
	hints := h.hintGen.Generate(r.Context(), card, eval.ComplexityProfile)

	// EP-078 W2: the verdict is the deterministic policy (L0) merged with the AC
	// gate and confidence; the LLM (eval.Requires) no longer blocks.
	blocked := signals.TlaRequired || !signals.SddComplete || !acResult.Passed || lowConfidence || vaultBlocked || antithesisTriggered || grillMeEligible

	// EP-078 W3 (L5): emit a deterministic decision record for every
	// classification so flakiness and false-positives are measurable offline.
	// The deciding layer is L1 when an advisory note was attached, else L0.
	decidingLayer := kanban.LayerDeterministic
	if len(advisory) > 0 {
		decidingLayer = kanban.LayerAdvisory
	}
	rec := kanban.GroomingDecisionRecord{
		CardID:                        card.ID,
		ContentHash:                   eval.ContentHash,
		SddComplete:                   signals.SddComplete,
		TlaRequired:                   signals.TlaRequired,
		Blocked:                       blocked,
		Confidence:                    verdict.Confidence,
		InvariantCount:                sigInput.InvariantCount,
		HasNondeterministicStateSpace: sigInput.HasNondeterministicStateSpace,
		DecidingLayer:                 decidingLayer,
	}
	slog.InfoContext(r.Context(), "grooming decision",
		"card_id", rec.CardID, "content_hash", rec.ContentHash,
		"sdd_complete", rec.SddComplete, "tla_required", rec.TlaRequired,
		"blocked", rec.Blocked, "confidence", rec.Confidence,
		"invariant_count", rec.InvariantCount,
		"nondeterministic", rec.HasNondeterministicStateSpace,
		"deciding_layer", string(rec.DecidingLayer))

	httputil.WriteJSON(w, http.StatusOK, withShape(groomingValidateResp{
		CardID:            card.ID,
		Groomed:           card.IsGroomed(),
		SddTlaEval:        eval,
		ComplexityProfile: eval.ComplexityProfile,
		AcCompleteness:    acResult,
		Signals:           signals,
		Advisory:          advisory,
		SuggestedTasks:    hints,
		GateCreated:       gateCreated,
		Confidence:        verdict.Confidence,
		VerifyIssues:      verdict.Issues,
		Blocked:           blocked,
		Antithesis:        antithesisVerdict,
	}))
}

// activeTaskCount counts the cardtasks that are not discarded: the number that the card shape limit is about.
func activeTaskCount(tasks []cardtaskdomain.CardTask) int {
	n := 0
	for _, t := range tasks {
		if t.Status != cardtaskdomain.StatusDiscarded {
			n++
		}
	}
	return n
}
