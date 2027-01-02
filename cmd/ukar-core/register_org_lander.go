package main

import (
	"net/http"
	"strings"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
	swarmhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/swarm"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// registerOrgLander wires claim-first card ownership and the single-writer Lander queue (EP-ORG-CHART-LANDER-01).
func registerOrgLander(mux *http.ServeMux, deps coreDeps) {
	if deps.pool == nil {
		return
	}
	repo := postgres.NewPgOrgLanderRepo(deps.pool)
	svc := swarmapp.NewOrgLanderService(repo, repo)
	actorResolver := newVerifiedActorResolver(deps.agentRoster, deps.identityGate)
	swarmhttp.NewOrgLanderHandlers(svc).
		WithActorInfoResolver(func(r *http.Request) (string, bool) {
			if claims, ok := rbac.APIKeyClaimsFromContext(r.Context()); ok && strings.TrimSpace(claims.KeyID) != "" {
				return strings.TrimSpace(claims.KeyID), claims.IsAdmin
			}
			if a := strings.TrimSpace(actorResolver(r)); a != "" {
				return a, false
			}
			return "local-admin", true
		}).
		Register(mux)
}
