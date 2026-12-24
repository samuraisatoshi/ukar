package icgapp_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// catalogStore embeds the shared fakeStore and seeds the entity/relation type
// catalogs, so policy-rule reference validation has something to check against.
type catalogStore struct {
	*fakeStore
	types     []icg.EntityType
	relations []icg.RelationType
}

func (c *catalogStore) ListEntityTypes(context.Context) ([]icg.EntityType, error) {
	return c.types, nil
}
func (c *catalogStore) ListRelationTypes(context.Context) ([]icg.RelationType, error) {
	return c.relations, nil
}

func newCatalogStore() *catalogStore {
	return &catalogStore{
		fakeStore: newFakeStore(),
		types: []icg.EntityType{
			{ID: "service"}, {ID: "redis"}, {ID: "vpc_connector"}, {ID: "waf"},
		},
		relations: []icg.RelationType{
			{ID: "protected-by"}, {ID: "deployed_to"}, {ID: "depends-on"},
		},
	}
}

func newPolicy(rule string) icg.Policy {
	return icg.Policy{
		ID:       "P-1",
		Domain:   icg.DomainNetworking,
		Severity: icg.SeverityWarning,
		Rule:     json.RawMessage(rule),
	}
}

// TestAddPolicy_UnknownRelation is the CD-1141 regression for the WAF case:
// must_have_relation "protected_by" must be rejected with a suggestion of the
// canonical "protected-by", not silently accepted.
func TestAddPolicy_UnknownRelation(t *testing.T) {
	svc := icgapp.NewService(newCatalogStore(), &fakePolicyStore{})
	err := svc.AddPolicy(context.Background(),
		newPolicy(`{"check":"must_have_relation","for_type":"waf","must_have_relation":"protected_by"}`))
	if !errors.Is(err, icg.ErrUnknownPolicyRef) {
		t.Fatalf("err = %v, want ErrUnknownPolicyRef", err)
	}
	if !strings.Contains(err.Error(), "protected-by") {
		t.Errorf("error should suggest canonical 'protected-by', got: %v", err)
	}
}

// TestAddPolicy_UnknownType is the CD-1141 regression for the SA case: for_type
// "cloud_run_service" must be rejected with a suggestion of the canonical "service".
func TestAddPolicy_UnknownType(t *testing.T) {
	svc := icgapp.NewService(newCatalogStore(), &fakePolicyStore{})
	err := svc.AddPolicy(context.Background(),
		newPolicy(`{"for_type":"cloud_run_service","condition":"metadata.service_account != null"}`))
	if !errors.Is(err, icg.ErrUnknownPolicyRef) {
		t.Fatalf("err = %v, want ErrUnknownPolicyRef", err)
	}
	if !strings.Contains(err.Error(), `"service"`) {
		t.Errorf("error should suggest canonical 'service', got: %v", err)
	}
}

// TestAddPolicy_ValidRefs confirms canonical names pass validation.
func TestAddPolicy_ValidRefs(t *testing.T) {
	svc := icgapp.NewService(newCatalogStore(), &fakePolicyStore{})
	err := svc.AddPolicy(context.Background(),
		newPolicy(`{"check":"must_have_relation","for_type":"waf","must_have_relation":"protected-by"}`))
	if err != nil {
		t.Fatalf("AddPolicy with valid refs: unexpected error: %v", err)
	}
}

// TestAddPolicy_EmptyCatalog confirms the skip-gracious behavior: with no catalog
// seeded (fresh workspace), validation must not block even a bogus reference.
func TestAddPolicy_EmptyCatalog(t *testing.T) {
	svc := icgapp.NewService(newFakeStore(), &fakePolicyStore{})
	err := svc.AddPolicy(context.Background(),
		newPolicy(`{"for_type":"totally_made_up","condition":"metadata.x != null"}`))
	if err != nil {
		t.Fatalf("AddPolicy with empty catalog should not block, got: %v", err)
	}
}
