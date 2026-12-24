package icgapp_test

import (
	"context"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

func reachabilityPolicy(t *testing.T) icg.Policy {
	return makePolicy(t, "private-resource-requires-connector", icg.DomainNetworking, icg.SeverityViolation, map[string]any{
		"check":    "requires_connector",
		"to_type":  "redis",
		"via_type": "vpc_connector",
		"message":  "consumer of private redis must attach a vpc_connector",
	})
}

// service uses redis but has NO vpc_connector edge → violation (the real failure).
func TestRequiresConnector_MissingConnector(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("prod:service:api", "service", "prod", "api", nil))
	store.addEntity(entity("prod:redis:cache", "redis", "prod", "cache", nil))
	store.addEdge(icg.Edge{ID: "e1", FromID: "prod:service:api", ToID: "prod:redis:cache", RelationType: "uses"})

	ps := &fakePolicyStore{policies: []icg.Policy{reachabilityPolicy(t)}}
	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil {
		t.Fatalf("eval: %v", err)
	}
	if report.Violations != 1 {
		t.Errorf("expected 1 violation (api uses redis sem connector), got %d", report.Violations)
	}
}

// service uses redis AND has a vpc_connector edge → pass.
func TestRequiresConnector_WithConnector(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("prod:service:api", "service", "prod", "api", nil))
	store.addEntity(entity("prod:redis:cache", "redis", "prod", "cache", nil))
	store.addEntity(entity("prod:vpc_connector:conn", "vpc_connector", "prod", "conn", nil))
	store.addEdge(icg.Edge{ID: "e1", FromID: "prod:service:api", ToID: "prod:redis:cache", RelationType: "uses"})
	store.addEdge(icg.Edge{ID: "e2", FromID: "prod:service:api", ToID: "prod:vpc_connector:conn", RelationType: "uses"})

	ps := &fakePolicyStore{policies: []icg.Policy{reachabilityPolicy(t)}}
	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil {
		t.Fatalf("eval: %v", err)
	}
	if report.Violations != 0 {
		t.Errorf("expected 0 violations (api tem connector), got %d", report.Violations)
	}
}

// no consumer of redis → rule skips, no violation.
func TestRequiresConnector_NoConsumer(t *testing.T) {
	store := newFakeStore()
	store.addEntity(entity("prod:service:api", "service", "prod", "api", nil))
	ps := &fakePolicyStore{policies: []icg.Policy{reachabilityPolicy(t)}}
	ev := icgapp.NewICGEvaluator(store, ps)
	report, err := ev.EvaluateEnv(context.Background(), testWorkspaceID, "prod")
	if err != nil {
		t.Fatalf("eval: %v", err)
	}
	if report.Violations != 0 {
		t.Errorf("expected 0 violations (sem consumidor de redis), got %d", report.Violations)
	}
}
