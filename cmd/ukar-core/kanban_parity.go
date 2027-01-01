package main

import (
	"context"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	arapp "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
	cardtaskinfra "github.com/samuraisatoshi/ukar/internal/infra/cardtask"
	kbinfra "github.com/samuraisatoshi/ukar/internal/infra/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	raginfra "github.com/samuraisatoshi/ukar/internal/infra/rag"
)

// buildCardPortsForWS wires the exact same gate ports for every workspace so
// non-default workspaces enforce parity with the boot workspace (ADR-018).
func buildCardPortsForWS(
	pool *pgxpool.Pool,
	deps coreDeps,
	dd dataDeps,
	wsID string,
	cardRepo *postgres.PgCardRepo,
	boardRepo *postgres.PgBoardRepo,
	gateRepo kanban.GateRepo,
	epicRepo kanban.EpicRepo,
	sprintRepo kanban.SprintRepo,
	ontoBridge *ontologyBridge,
	formalDrift kbapp.FormalDriftChecker,
) kbapp.CardPorts {
	var scopeFresh kbapp.ScopeDocFreshnessPort
	if deps.ragSvc != nil {
		scopeFresh = raginfra.NewScopeDocFreshnessAdapter(deps.ragSvc)
	}
	var reviewFresh kbapp.ReviewFreshnessPort
	if dd.analyzeJobs != nil || dd.ragIndexJobs != nil || dd.timestamps != nil {
		reviewFresh = kbinfra.NewReviewFreshnessAdapter(dd.analyzeJobs, dd.ragIndexJobs, wsID).WithTimestampStore(dd.timestamps)
	}
	return kbapp.CardPorts{
		Reader:            cardRepo,
		Writer:            cardRepo,
		Criteria:          cardRepo,
		Links:             cardRepo,
		Board:             boardRepo,
		Gates:             gateRepo,
		Metadata:          cardRepo,
		Epics:             epicRepo,
		Sprints:           sprintRepo,
		Lifecycle: func() *kbapp.SprintService {
			svc := kbapp.NewSprintService(sprintRepo, cardRepo, deps.clock)
			if deps.mans != nil {
				svc.WithOnClose(func(_ context.Context, sp kanban.Sprint) {
					deps.mans.EnqueueSprintClose(wsID, sp)
				})
			}
			return svc
		}(),
		ScopeDocFreshness: scopeFresh,
		CardTaskChecker:   kbinfra.NewHasTasksAdapter(cardtaskinfra.NewPgCardTaskRepository(pool, wsID)),
		ReviewFreshness:   reviewFresh,
		Ontology:          ontoBridge,
		OntologyGate:      newOntologySprint6Adapter(pool, deps.ontologySvc, deps.wsRepo),
		OntologyWorkflow:  newOntologyWorkflowAdapter(pool, deps.wsRepo, dd.entityRepo, dd.dmOntoAdapter, dd.conformanceSvc, deps.ontologySvc),
		VerdictChecker:    pgVerdictChecker{pool: pool},
		FormalDrift:       formalDrift,
		DecisionGate: func() kbapp.DecisionGateChecker { if pool == nil { return nil }; return kbapp.NewDDRService(postgres.NewPgDDRRepo(pool)) }(),
		OnCardDone: func() func(context.Context, string, kanban.Card) {
			if deps.mans == nil {
				return nil
			}
			return deps.mans.onCardDone
		}(),
	}
}

func applyGovernanceParity(gov *kbapp.GovernanceService, pool *pgxpool.Pool, deps coreDeps, dd dataDeps, wsID string) *kbapp.GovernanceService {
	if dd.toolIntegrity != nil {
		gov = gov.WithToolIntegrity(dd.toolIntegrity, wsID)
	}
	if deps.ontologySvc != nil {
		gov = gov.WithOntologyGates(
			wsID,
			newOntologySprint6Adapter(pool, deps.ontologySvc, deps.wsRepo),
			newOntologyWorkflowAdapter(pool, deps.wsRepo, dd.entityRepo, dd.dmOntoAdapter, dd.conformanceSvc, deps.ontologySvc),
		)
	}
	return gov
}

type pgDoingCardChecker struct {
	pool *pgxpool.Pool
}

func (c pgDoingCardChecker) HasDoingCard(ctx context.Context, workspaceID string) (bool, error) {
	if c.pool == nil {
		return false, nil
	}
	cards, err := postgres.NewPgCardRepo(c.pool, workspaceID).ListCards(ctx, kanban.CardFilter{Status: kanban.StatusDoing})
	if err != nil {
		return false, err
	}
	return len(cards) > 0, nil
}

type pgVerdictChecker struct {
	pool *pgxpool.Pool
}

func (c pgVerdictChecker) HasIndependentVerdict(ctx context.Context, workspaceID, cardID, author string) (bool, error) {
	if c.pool == nil {
		return false, nil
	}
	var ok bool
	err := c.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM kanban_stack_verdicts
			WHERE workspace_id = $1
			  AND card_id = $2
			  AND verdict = $4
			  AND TRIM(judge_id) <> ''
			  AND LOWER(TRIM(judge_id)) <> LOWER(TRIM($3))
			  AND LOWER(TRIM(judge_id)) <> LOWER(TRIM(author_id))
		)`, workspaceID, cardID, author, string(kanban.VerdictPass)).Scan(&ok)
	return ok, err
}

type agentRosterLister interface {
	List() []arapp.RosterEntry
}

type actorIdentityAuthorizer interface {
	Authorize(ctx context.Context, workspaceID, alias, secret, action string) bool
}

func newVerifiedActorResolver(roster agentRosterLister, gate actorIdentityAuthorizer) func(*http.Request) string {
	return func(r *http.Request) string {
		if claims, ok := rbac.APIKeyClaimsFromContext(r.Context()); ok && strings.TrimSpace(claims.KeyID) != "" {
			return strings.TrimSpace(claims.KeyID)
		}
		sid := strings.TrimSpace(r.Header.Get("X-Ukar-Session-ID"))
		if sid == "" || roster == nil {
			return ""
		}
		secret := strings.TrimSpace(r.Header.Get("X-Ukar-Identity-Secret"))
		for _, e := range roster.List() {
			if !e.Online || e.SessionID != sid {
				continue
			}
			alias := strings.TrimSpace(e.Alias)
			ws := strings.TrimSpace(e.WorkspaceID)
			if gate != nil {
				if alias == "" || ws == "" || !gate.Authorize(r.Context(), ws, alias, secret, "kanban.actor") {
					return ""
				}
			}
			if alias != "" {
				return alias
			}
			return e.SessionID
		}
		return ""
	}
}
