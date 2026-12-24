package contract

import (
	"context"
	"errors"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
)

type fakeDependentsRepo struct {
	domain.ContractDependentRepository
	byContract      map[string][]domain.ContractDependent
	listByContractN int
}

func (f *fakeDependentsRepo) ListByContract(_ context.Context, contractID string) ([]domain.ContractDependent, error) {
	f.listByContractN++
	return f.byContract[contractID], nil
}

type fakeNotifier struct {
	calls    []string
	payload  map[string]NotificationPayload
	payloads []NotificationPayload
	failFor  map[string]bool
}

func newFakeNotifier() *fakeNotifier {
	return &fakeNotifier{payload: map[string]NotificationPayload{}, failFor: map[string]bool{}}
}

func (f *fakeNotifier) Notify(_ context.Context, dependentWorkspaceID string, payload NotificationPayload) error {
	f.calls = append(f.calls, dependentWorkspaceID)
	f.payload[dependentWorkspaceID] = payload
	f.payloads = append(f.payloads, payload)
	if f.failFor[dependentWorkspaceID] {
		return errors.New("boom: delivery failed for " + dependentWorkspaceID)
	}
	return nil
}

func testContractForNotify(id, owner string) domain.Contract {
	return domain.Contract{
		ID: id, ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: owner, OwnerDomain: "orders-api",
		Version: domain.SemVer{Major: 1, Minor: 1, Patch: 0}, Status: domain.StatusStable,
		ContentHash: "h2", VaultPath: "contracts/" + id + ".md", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
}

func TestNotificationService_NoOpNeverNotifies(t *testing.T) {
	deps := &fakeDependentsRepo{byContract: map[string][]domain.ContractDependent{
		"c1": {{ContractID: "c1", DependentWorkspaceID: "BACK-END"}},
	}}
	notifier := newFakeNotifier()
	svc := NewNotificationService(deps, notifier, nil)

	err := svc.NotifyDependents(context.Background(), testContractForNotify("c1", "acme-api"), ChangeResult{Changed: false})
	if err != nil {
		t.Fatalf("NotifyDependents: %v", err)
	}
	if len(notifier.calls) != 0 {
		t.Fatalf("Notify calls = %d, want 0 (Changed=false must never notify)", len(notifier.calls))
	}
	if deps.listByContractN != 0 {
		t.Fatalf("ListByContract calls = %d, want 0 (short-circuit before even listing)", deps.listByContractN)
	}
}

func TestNotificationService_NoDependentsIsNoOp(t *testing.T) {
	deps := &fakeDependentsRepo{byContract: map[string][]domain.ContractDependent{}}
	notifier := newFakeNotifier()
	svc := NewNotificationService(deps, notifier, nil)

	err := svc.NotifyDependents(context.Background(), testContractForNotify("c1", "acme-api"), ChangeResult{Changed: true, NewVersion: domain.SemVer{Major: 1, Minor: 1, Patch: 0}})
	if err != nil {
		t.Fatalf("NotifyDependents: %v", err)
	}
	if len(notifier.calls) != 0 {
		t.Fatalf("Notify calls = %d, want 0 (no dependents registered)", len(notifier.calls))
	}
}

func TestNotificationService_NotifiesAllDependentsWithStructuredPayload(t *testing.T) {
	deps := &fakeDependentsRepo{byContract: map[string][]domain.ContractDependent{
		"c1": {
			{ContractID: "c1", DependentWorkspaceID: "BACK-END"},
			{ContractID: "c1", DependentWorkspaceID: "CLIENT-PORTAL"},
		},
	}}
	notifier := newFakeNotifier()
	svc := NewNotificationService(deps, notifier, nil)

	c := testContractForNotify("c1", "acme-api")
	result := ChangeResult{Changed: true, OldVersion: domain.SemVer{Major: 1}, NewVersion: domain.SemVer{Major: 1, Minor: 1}, Breaking: false}
	if err := svc.NotifyDependents(context.Background(), c, result); err != nil {
		t.Fatalf("NotifyDependents: %v", err)
	}

	if len(notifier.calls) != 2 {
		t.Fatalf("Notify calls = %d, want 2", len(notifier.calls))
	}
	p := notifier.payload["BACK-END"]
	if p.ContractID != "c1" || p.OwnerWorkspaceID != "acme-api" || p.NewVersion != "1.1.0" || p.OldVersion != "1.0.0" {
		t.Fatalf("unexpected payload: %+v", p)
	}
}

// TestNotificationService_PayloadCarriesOwnerAndDependentDomain covers the
// review fix: OwnerDomain was added to the struct but never assigned from
// c.OwnerDomain, and a workspace subscribed under multiple domains needs
// each delivery to carry its OWN DependentDomain — not a byte-identical
// payload it cannot attribute to a specific subscription.
func TestNotificationService_PayloadCarriesOwnerAndDependentDomain(t *testing.T) {
	deps := &fakeDependentsRepo{byContract: map[string][]domain.ContractDependent{
		"c1": {
			{ContractID: "c1", DependentWorkspaceID: "BACK-END", DependentDomain: "reporting"},
			{ContractID: "c1", DependentWorkspaceID: "BACK-END", DependentDomain: "billing"},
		},
	}}
	notifier := newFakeNotifier()
	svc := NewNotificationService(deps, notifier, nil)

	c := testContractForNotify("c1", "acme-api")
	if err := svc.NotifyDependents(context.Background(), c, ChangeResult{Changed: true}); err != nil {
		t.Fatalf("NotifyDependents: %v", err)
	}

	if len(notifier.calls) != 2 {
		t.Fatalf("Notify calls = %d, want 2 (one per DependentDomain subscription)", len(notifier.calls))
	}
	seen := map[string]bool{}
	for _, p := range notifier.payloads {
		if p.OwnerDomain != "orders-api" {
			t.Fatalf("payload.OwnerDomain = %q, want %q (c.OwnerDomain must be forwarded)", p.OwnerDomain, "orders-api")
		}
		seen[p.DependentDomain] = true
	}
	if !seen["reporting"] || !seen["billing"] {
		t.Fatalf("dependent domains seen = %+v, want both reporting and billing represented", seen)
	}
}

func TestNotificationService_OneFailureDoesNotAbortTheRest(t *testing.T) {
	deps := &fakeDependentsRepo{byContract: map[string][]domain.ContractDependent{
		"c1": {
			{ContractID: "c1", DependentWorkspaceID: "BACK-END"},
			{ContractID: "c1", DependentWorkspaceID: "CLIENT-PORTAL"},
			{ContractID: "c1", DependentWorkspaceID: "demo-web"},
		},
	}}
	notifier := newFakeNotifier()
	notifier.failFor["CLIENT-PORTAL"] = true

	var failed []string
	svc := NewNotificationService(deps, notifier, func(ws string, err error) { failed = append(failed, ws) })

	c := testContractForNotify("c1", "acme-api")
	err := svc.NotifyDependents(context.Background(), c, ChangeResult{Changed: true})
	if err != nil {
		t.Fatalf("NotifyDependents: %v", err)
	}
	if len(notifier.calls) != 3 {
		t.Fatalf("Notify calls = %d, want 3 (all dependents attempted despite 1 failure)", len(notifier.calls))
	}
	if len(failed) != 1 || failed[0] != "CLIENT-PORTAL" {
		t.Fatalf("onDeliveryFailure calls = %+v, want exactly [CLIENT-PORTAL]", failed)
	}
}

func TestNotificationService_ListByContractErrorPropagates(t *testing.T) {
	errRepo := &errListDependentsRepo{err: errors.New("boom: db down")}
	notifier := newFakeNotifier()
	svc := NewNotificationService(errRepo, notifier, nil)

	err := svc.NotifyDependents(context.Background(), testContractForNotify("c1", "acme-api"), ChangeResult{Changed: true})
	if err == nil || err.Error() != "boom: db down" {
		t.Fatalf("error = %v, want the raw ListByContract error propagated", err)
	}
	if len(notifier.calls) != 0 {
		t.Fatalf("Notify calls = %d, want 0 (must not attempt delivery when listing dependents failed)", len(notifier.calls))
	}
}

type errListDependentsRepo struct {
	domain.ContractDependentRepository
	err error
}

func (f *errListDependentsRepo) ListByContract(context.Context, string) ([]domain.ContractDependent, error) {
	return nil, f.err
}
