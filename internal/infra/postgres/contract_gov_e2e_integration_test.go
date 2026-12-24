//go:build integration

package postgres_test

// contract_gov_e2e_integration_test.go — CD-CONTRACT-T1: full-cycle
// regression for EP-CONTRACT-GOV against a real Postgres (testcontainers,
// same skip-gracefully pattern as orchops_group_authz_integration_test.go):
// register -> subscribe -> breaking change -> durable A2A notification
// (even with the dependent "offline") -> changelog -> hybrid gate-check
// (Blocked with proof, Advisory without).
//
// relationConsumerAdapter and a2aDependentNotifier are unexported in
// cmd/ukar-core (package main) — faithfully reproduced here rather than
// imported, including the REVERSE "to:"+fqn query direction (CD-CONTRACT-C1
// review finding: using "from:" or dmapp.ImpactService would invert the
// gate's semantics).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	appbroker "github.com/samuraisatoshi/ukar/internal/app/broker"
	appcontract "github.com/samuraisatoshi/ukar/internal/app/contract"
	domainbroker "github.com/samuraisatoshi/ukar/internal/domain/broker"
	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

type e2eTestClock struct{}

func (e2eTestClock) Now() time.Time { return time.Now().UTC() }

// relationConsumerAdapter mirrors cmd/ukar-core/register_infra.go's unexported
// adapter: Query(ctx, ws, "to:"+fqn) returns edges pointing AT fqn; each
// edge's From is a consumer. Must NOT use "from:" or dmapp.ImpactService —
// that walks the opposite direction (what fqn depends on).
type e2eRelationConsumerAdapter struct{ relations domainmap.RelationQuerier }

func (a *e2eRelationConsumerAdapter) Consumers(ctx context.Context, workspaceID, fqn string) ([]string, error) {
	rels, err := a.relations.Query(ctx, workspaceID, "to:"+fqn)
	if err != nil {
		return nil, err
	}
	consumers := make([]string, 0, len(rels))
	for _, rel := range rels {
		consumers = append(consumers, rel.From)
	}
	return consumers, nil
}

// e2eA2ADependentNotifier mirrors cmd/ukar-core/register_contract.go's
// unexported a2aDependentNotifier.
type e2eA2ADependentNotifier struct {
	roster   *appregistry.SessionRoster
	delivery *appregistry.BrokerDeliveryPort
}

func (n e2eA2ADependentNotifier) Notify(ctx context.Context, dependentWorkspaceID string, payload appcontract.NotificationPayload) error {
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

func e2eSha256Hasher(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// contractGovE2EDeps bundles every real (non-fake) service the regression
// wires against a single live Postgres pool.
type contractGovE2EDeps struct {
	contracts    *postgres.PgContractRepository
	dependents   *postgres.PgContractDependentRepository
	registration *appcontract.RegistrationService
	notification *appcontract.NotificationService
	gate         *appcontract.EvolutionGateService
	roster       *appregistry.SessionRoster
	inbox        *postgres.PgAgentInboxRepo
	relations    *postgres.PgRelationRepo
}

func setupContractGovE2E(t *testing.T) (context.Context, contractGovE2EDeps) {
	t.Helper()
	ctx := context.Background()

	ctr, err := tcpostgres.Run(ctx, "pgvector/pgvector:pg16",
		tcpostgres.WithDatabase("ukar"),
		tcpostgres.WithUsername("ukar"),
		tcpostgres.WithPassword("ukar"),
		testcontainers.WithWaitStrategy(
			wait.ForListeningPort("5432/tcp").WithStartupTimeout(120*time.Second),
		),
	)
	if err != nil {
		t.Skipf("container runtime unavailable (skip): %v", err)
	}
	t.Cleanup(func() { _ = ctr.Terminate(ctx) })

	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
	pool, err := postgres.NewPool(ctx, postgres.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })

	contracts := postgres.NewPgContractRepository(pool)
	dependents := postgres.NewPgContractDependentRepository(pool)
	relations := postgres.NewPgRelationRepo(pool)
	inbox := postgres.NewPgAgentInboxRepo(pool)

	brokerEngine := appbroker.NewBrokerEngine(appbroker.Config{}, e2eTestClock{})
	brokerEngine.Start(ctx)
	t.Cleanup(brokerEngine.Stop)
	brokerDelivery := appregistry.NewBrokerDeliveryPortWithInbox(brokerEngine, inbox)
	roster := appregistry.NewSessionRoster(0)

	registration := appcontract.NewRegistrationService(contracts, time.Now, e2eSha256Hasher)
	notification := appcontract.NewNotificationService(dependents, e2eA2ADependentNotifier{roster: roster, delivery: brokerDelivery}, nil)
	gate := appcontract.NewEvolutionGateService(dependents, &e2eRelationConsumerAdapter{relations: relations})

	return ctx, contractGovE2EDeps{
		contracts: contracts, dependents: dependents, registration: registration,
		notification: notification, gate: gate, roster: roster, inbox: inbox, relations: relations,
	}
}

// TestContractGovE2E_FullCycle covers the complete promised cycle: register
// -> subscribe -> breaking change -> durable A2A notification (dependent
// never "announced" as online) -> changelog -> hybrid gate-check
// (Blocked with proof, Advisory without).
func TestContractGovE2E_FullCycle(t *testing.T) {
	ctx, d := setupContractGovE2E(t)

	const (
		ownerWS         = "acme-api-E2E"
		ownerDomain     = "orders-api-e2e"
		dependentWS     = "BACK-END-E2E"
		dependentDomain = "consumer-domain-e2e"
		contractID      = "contracts/e2e/menu-api.md"
		vaultPath       = "contracts/e2e/menu-api.md"
		contentX        = "## Descrição\n\ncontent X — versao inicial"
		contentY        = "## Descrição\n\ncontent Y — mudanca breaking"
	)

	// (1) workspace A registra contrato com content X.
	resultX, err := d.registration.Register(ctx, appcontract.RegisterRequest{
		ContractID: contractID, ContractType: domain.ContractTypeRESTAPI,
		OwnerWorkspaceID: ownerWS, OwnerDomain: ownerDomain, VaultPath: vaultPath, Content: contentX,
	})
	if err != nil {
		t.Fatalf("Register content X: %v", err)
	}
	if !resultX.Changed {
		t.Fatal("first registration must report Changed=true")
	}

	// (2) workspace B se inscreve como dependente.
	dep, err := domain.NewContractDependent(contractID, ownerWS, ownerDomain, dependentWS, dependentDomain, time.Now())
	if err != nil {
		t.Fatalf("NewContractDependent: %v", err)
	}
	if err := d.dependents.Add(ctx, dep); err != nil {
		t.Fatalf("dependents.Add: %v", err)
	}

	// (3) workspace A registra content Y (breaking=true, major bump).
	resultY, err := d.registration.Register(ctx, appcontract.RegisterRequest{
		ContractID: contractID, ContractType: domain.ContractTypeRESTAPI,
		OwnerWorkspaceID: ownerWS, OwnerDomain: ownerDomain, VaultPath: vaultPath, Content: contentY,
		DeclaredBump: domain.BumpMajor, Breaking: true, Notes: "breaking change for E2E",
	})
	if err != nil {
		t.Fatalf("Register content Y: %v", err)
	}
	if !resultY.Changed || !resultY.Breaking {
		t.Fatalf("second registration = %+v, want Changed=true Breaking=true", resultY)
	}

	c, err := d.contracts.Get(ctx, contractID)
	if err != nil {
		t.Fatalf("Get after change: %v", err)
	}

	// (4) NotificationService entrega aviso a B via A2A — B NUNCA foi
	// anunciado no roster (offline o tempo todo): Resolve falha, cai em
	// InstanceIDForSession determinístico, e o inbox durável recebe a
	// mensagem de qualquer forma (persistido antes de qualquer publish).
	if _, ok := d.roster.Resolve(dependentWS); ok {
		t.Fatal("test setup invariant broken: dependentWS must NOT be resolvable (simulating offline)")
	}
	if err := d.notification.NotifyDependents(ctx, c, resultY); err != nil {
		t.Fatalf("NotifyDependents: %v", err)
	}
	offlineInstanceID := appregistry.InstanceIDForSession(dependentWS)
	messages, err := d.inbox.DrainPending(ctx, offlineInstanceID)
	if err != nil {
		t.Fatalf("DrainPending: %v", err)
	}
	if len(messages) != 1 {
		t.Fatalf("got %d durable inbox messages for the offline dependent, want 1", len(messages))
	}
	var payload appcontract.NotificationPayload
	if err := json.Unmarshal([]byte(messages[0].Payload), &payload); err != nil {
		t.Fatalf("unmarshal notification payload: %v", err)
	}
	if payload.ContractID != contractID || !payload.Breaking || payload.NewVersion != "2.0.0" {
		t.Fatalf("payload = %+v, want ContractID=%q Breaking=true NewVersion=2.0.0", payload, contractID)
	}

	// (5) contract.changelog mostra 2 versões.
	versions, err := d.contracts.ListVersions(ctx, contractID)
	if err != nil {
		t.Fatalf("ListVersions: %v", err)
	}
	if len(versions) != 2 {
		t.Fatalf("got %d versions, want 2 (initial + breaking change)", len(versions))
	}
	if versions[0].Version.String() != "1.0.0" || versions[1].Version.String() != "2.0.0" {
		t.Fatalf("versions = [%s, %s], want [1.0.0, 2.0.0]", versions[0].Version, versions[1].Version)
	}

	// (6a) cenário Blocked: novo contrato correlacionado a um símbolo com
	// consumidor real provado via domain map (relação reversa from=consumidor,
	// to=fqn-do-contrato) + author declara a mudança como não-breaking.
	const blockedFQN = "pkg.MenuContractSymbol"
	const consumerFQN = "pkg.MenuConsumer"
	blockedContractID := contractID + "-blocked"
	if _, err := d.registration.Register(ctx, appcontract.RegisterRequest{
		ContractID: blockedContractID, ContractType: domain.ContractTypeRESTAPI,
		OwnerWorkspaceID: ownerWS, OwnerDomain: ownerDomain, VaultPath: blockedContractID, Content: "## Descrição\n\nv1",
		LinkedSymbolFQN: blockedFQN,
	}); err != nil {
		t.Fatalf("Register blocked-scenario contract: %v", err)
	}
	if err := d.relations.Save(ctx, domainmap.Relation{
		From: consumerFQN, To: blockedFQN, Kind: domainmap.RelationKindCalls,
		Confidence: 1.0, WorkspaceID: ownerWS,
	}); err != nil {
		t.Fatalf("seed relation: %v", err)
	}
	blockedContract, err := d.contracts.Get(ctx, blockedContractID)
	if err != nil {
		t.Fatalf("Get blocked contract: %v", err)
	}
	blockedResult, err := d.gate.Evaluate(ctx, blockedContract, appcontract.ChangeResult{Changed: true, Breaking: false})
	if err != nil {
		t.Fatalf("gate.Evaluate (blocked scenario): %v", err)
	}
	if blockedResult.Decision != appcontract.GateBlocked {
		t.Fatalf("Decision = %v, want GateBlocked (real domain-map evidence + under-declared severity)", blockedResult.Decision)
	}
	if blockedResult.SuggestedVersion == "" || blockedResult.Plan == "" || len(blockedResult.Evidence) == 0 {
		t.Fatalf("blocked result = %+v, want non-empty SuggestedVersion/Plan/Evidence", blockedResult)
	}

	// (6b) cenário Advisory: contrato sem correlação nenhuma (sem
	// linked_symbol_fqn, sem dependentes registrados) -> nada pra provar.
	advisoryContractID := contractID + "-advisory"
	if _, err := d.registration.Register(ctx, appcontract.RegisterRequest{
		ContractID: advisoryContractID, ContractType: domain.ContractTypeRESTAPI,
		OwnerWorkspaceID: ownerWS, OwnerDomain: ownerDomain, VaultPath: advisoryContractID, Content: "## Descrição\n\nv1",
	}); err != nil {
		t.Fatalf("Register advisory-scenario contract: %v", err)
	}
	advisoryContract, err := d.contracts.Get(ctx, advisoryContractID)
	if err != nil {
		t.Fatalf("Get advisory contract: %v", err)
	}
	advisoryResult, err := d.gate.Evaluate(ctx, advisoryContract, appcontract.ChangeResult{Changed: true, Breaking: false})
	if err != nil {
		t.Fatalf("gate.Evaluate (advisory scenario): %v", err)
	}
	if advisoryResult.Decision != appcontract.GateAdvisory {
		t.Fatalf("Decision = %v, want GateAdvisory (no evidence of any consumer)", advisoryResult.Decision)
	}
}

var _ domainbroker.Clock = e2eTestClock{}
