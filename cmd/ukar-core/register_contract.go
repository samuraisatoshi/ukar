package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	appcontract "github.com/samuraisatoshi/ukar/internal/app/contract"
	domaincontract "github.com/samuraisatoshi/ukar/internal/domain/contract"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	contracthttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/contract"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// a2aDependentNotifier implements appcontract.DependentNotifier by delivering
// through the same A2A roster + durable broker inbox that agent.send uses
// (internal/infra/httpapi/agents/session.go) — workspace_id doubles as the
// roster alias in this system's convention. No routing_token/circuit-breaker
// handling here: those exist for the general agent.send surface and don't
// apply to this narrower best-effort notification path (CD-CONTRACT-D1
// scope doc).
type a2aDependentNotifier struct {
	roster   *appregistry.SessionRoster
	delivery *appregistry.BrokerDeliveryPort
}

func (n a2aDependentNotifier) Notify(ctx context.Context, dependentWorkspaceID string, payload appcontract.NotificationPayload) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	target, ok := n.roster.Resolve(dependentWorkspaceID)
	if !ok {
		if id, ok2 := n.roster.ResolveStale(dependentWorkspaceID); ok2 {
			target = id
		} else {
			target = appregistry.InstanceIDForSession(dependentWorkspaceID)
		}
	}
	if idAddr, ok := n.roster.FixedIdentityInbox(dependentWorkspaceID); ok {
		target = idAddr
	}
	return n.delivery.Deliver(ctx, target, string(body), nil)
}

func sha256Hasher(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// ragContractIndexerAdapter implements contracthttp.ContractIndexer by
// wrapping ragapp.Service.IndexContract (CD-CONTRACT-F1) — reindexing the
// contract's full current document on every Register call where Changed=
// true, so every existing chunk (including current_version metadata) is
// refreshed via upsert-by-ID and a search never surfaces a stale version.
// indexFn is a method value (not the concrete *ragapp.Service type) so this
// file doesn't need to import internal/app/rag.
type ragContractIndexerAdapter struct {
	indexFn func(ctx context.Context, ownerWorkspaceID string, docs ...domrag.Document) error
}

func (a ragContractIndexerAdapter) IndexContract(ctx context.Context, ownerWorkspaceID, content string, c domaincontract.Contract) error {
	doc := domrag.Document{
		ID:     c.ID,
		Source: c.VaultPath,
		Text:   content,
		Metadata: map[string]string{
			"contract_id":        c.ID,
			"contract_type":      string(c.ContractType),
			"owner_workspace_id": c.OwnerWorkspaceID,
			"owner_domain":       c.OwnerDomain,
			"status":             string(c.Status),
			"current_version":    c.Version.String(),
			"vault_path":         c.VaultPath,
		},
	}
	return a.indexFn(ctx, ownerWorkspaceID, doc)
}

// registerContract wires the EP-CONTRACT-GOV canonical contract registry.
// Unlike kanban/cardtask, the contract repos are NOT workspace-bound — a
// single shared pool-backed instance serves every workspace, since the
// registry is inherently cross-workspace by design (CD-CONTRACT-A3).
func registerContract(deps coreDeps, mux *http.ServeMux) {
	contracts := postgres.NewPgContractRepository(deps.pool)
	dependents := postgres.NewPgContractDependentRepository(deps.pool)

	contracthttp.NewContractDependentHandlers(dependents, contracts, deps.workspaceID).
		WithAuthorizer(deps.wsAuthSvc). // CD-CONTRACT-D2: subscribe as an authorized group component
		Register(mux)

	contracthttp.NewContractChangelogHandlers(contracts).Register(mux) // CD-CONTRACT-D3

	// CD-CONTRACT-D1: register/get/list, composing RegistrationService (B1)
	// + NotificationService (B2) over the real A2A transport.
	registration := appcontract.NewRegistrationService(contracts, time.Now, sha256Hasher)
	notifier := a2aDependentNotifier{roster: deps.agentRoster, delivery: deps.brokerDelivery}
	notification := appcontract.NewNotificationService(dependents, notifier, nil)
	contracthttp.NewContractHandlers(registration, notification, contracts).
		WithIndexer(ragContractIndexerAdapter{indexFn: deps.ragSvc.IndexContract}). // CD-CONTRACT-F1
		Register(mux)

	// CD-CONTRACT-D4: on-demand gate-check — a caller decides whether a
	// hypothetical declared severity would be Blocked BEFORE calling
	// contract.register. Built fresh here rather than shared with the C2
	// wiring in register_infra.go (same stateless-repo-reconstruction
	// pattern already used across register_*.go).
	gate := appcontract.NewEvolutionGateService(
		dependents,
		&relationConsumerAdapter{relations: postgres.NewPgRelationRepo(deps.pool)},
	)
	contracthttp.NewContractGateCheckHandlers(contracts, gate).Register(mux)
}
