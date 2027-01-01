package main

import (
	"context"
	"net/http"
	"strings"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
	kbhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// registerDDR wires the workspace-scoped DDR service, executable PostgreSQL
// review policy, Ontology projection (DEC-DDR-<id> + RelSupersedes), and MANS
// terminal event hooks (live -> decision, rejected -> failed_attempt).
func registerDDR(mux *http.ServeMux, deps coreDeps) kbapp.DecisionGateChecker {
	repo := postgres.NewPgDDRRepo(deps.pool)
	svc := kbapp.NewDDRService(repo).
		WithPolicyRepo(repo).
		WithOnFinalized(func(ctx context.Context, wsID string, d kanban.DDR) {
			projectDDRToOntology(ctx, deps.ontologySvc, wsID, d)
			if deps.mans != nil {
				deps.mans.EnqueueDDRFinalized(wsID, d)
			}
		})
	actorResolver := newVerifiedActorResolver(deps.agentRoster, deps.identityGate)
	kbhttp.NewDDRHandlers(svc).
		WithActorResolver(actorResolver).
		WithActorInfoResolver(func(r *http.Request) (string, string, bool) {
			if claims, ok := rbac.APIKeyClaimsFromContext(r.Context()); ok && strings.TrimSpace(claims.KeyID) != "" {
				if claims.IsAdmin {
					return strings.TrimSpace(claims.KeyID), "human", true
				}
				return strings.TrimSpace(claims.KeyID), "agent", false
			}
			if a := strings.TrimSpace(actorResolver(r)); a != "" {
				return a, "agent", false
			}
			return "local-admin", "human", true
		}).
		Register(mux)
	return svc
}

func projectDDRToOntology(ctx context.Context, onto *ontoapp.Service, wsID string, d kanban.DDR) {
	if onto == nil || strings.TrimSpace(wsID) == "" || strings.TrimSpace(d.ID) == "" {
		return
	}
	nodeID := "DEC-DDR-" + strings.TrimSpace(d.ID)
	switch d.Status {
	case kanban.DDRStatusLive:
		_, _ = onto.UpsertNode(ctx, ontoapp.UpsertNodeInput{
			ID:          nodeID,
			WorkspaceID: wsID,
			Kind:        ontodomain.NodeDecision,
			Title:       d.Title,
			Description: d.Decision,
			Status:      ontodomain.StatusVerified,
		})
		if strings.TrimSpace(d.CardID) != "" {
			_, _ = onto.LinkEdge(ctx, ontoapp.LinkEdgeInput{
				ID:          "ddr:" + d.ID + ":card:" + d.CardID,
				WorkspaceID: wsID,
				FromKind:    ontodomain.EndpointKanbanCard,
				FromID:      d.CardID,
				ToKind:      ontodomain.EndpointOntology,
				ToID:        nodeID,
				Kind:        ontodomain.RelAddresses,
				Status:      ontodomain.StatusVerified,
				TargetHash:  d.ContentHash,
			})
		}
	case kanban.DDRStatusSuperseded:
		if strings.TrimSpace(d.SupersededBy) != "" {
			supNode := "DEC-DDR-" + strings.TrimSpace(d.SupersededBy)
			_, _ = onto.LinkEdge(ctx, ontoapp.LinkEdgeInput{
				ID:          "ddr:supersedes:" + d.SupersededBy + ":" + d.ID,
				WorkspaceID: wsID,
				FromKind:    ontodomain.EndpointOntology,
				FromID:      supNode,
				ToKind:      ontodomain.EndpointOntology,
				ToID:        nodeID,
				Kind:        ontodomain.RelSupersedes,
				Status:      ontodomain.StatusVerified,
			})
		}
	}
}
