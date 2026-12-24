package contract

import (
	"context"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
)

// NotificationPayload is the structured message delivered to each dependent
// workspace when a contract changes. Always JSON-shaped, never free text —
// dependents parse it programmatically (CD-CONTRACT-B2 scope doc).
type NotificationPayload struct {
	ContractID       string `json:"contract_id"`
	ContractType     string `json:"contract_type"`
	OwnerWorkspaceID string `json:"owner_workspace_id"`
	// OwnerDomain is the producing feature/domain within OwnerWorkspaceID
	// (CD-CONTRACT-DOMAIN-REF) — informational for the dependent, not yet used
	// for delivery routing (EP-A2A-REAL-EXECUTOR would be the place to route
	// to a specific domain-agent instead of the whole workspace).
	OwnerDomain string `json:"owner_domain"`
	// DependentDomain is the specific subscription this payload was delivered
	// for (CD-CONTRACT-DOMAIN-REF) — a dependent workspace subscribed under
	// several domains receives one notification per domain, each carrying its
	// own DependentDomain so the recipient can tell which subscription fired
	// without guessing from an otherwise-identical payload.
	DependentDomain string `json:"dependent_domain"`
	OldVersion      string `json:"old_version"`
	NewVersion      string `json:"new_version"`
	Breaking        bool   `json:"breaking"`
	VaultPath       string `json:"vault_path"`
}

// DependentNotifier delivers a NotificationPayload to a single dependent
// workspace. Defined here (app layer), not in the domain: it is an
// infrastructure dependency (A2A transport), not a domain concept. The real
// adapter (wrapping the A2A roster + delivery port already used by
// agent.send) is wired in CD-CONTRACT-D1 — this package only depends on the
// interface, so it is fully testable with a fake.
type DependentNotifier interface {
	Notify(ctx context.Context, dependentWorkspaceID string, payload NotificationPayload) error
}

// NotificationService notifies every registered dependent when a contract
// changes.
type NotificationService struct {
	dependents domain.ContractDependentRepository
	notifier   DependentNotifier
	// onDeliveryFailure is called for each dependent whose delivery failed
	// (best-effort semantics: one failure must never abort the rest). Defaults
	// to a no-op if nil is passed to NewNotificationService.
	onDeliveryFailure func(dependentWorkspaceID string, err error)
}

// NewNotificationService constructs a NotificationService. repo and notifier
// are mandatory (invalid dependency is fatal, not a lazy first-use panic).
// onFailure may be nil (defaults to a no-op logger).
func NewNotificationService(dependents domain.ContractDependentRepository, notifier DependentNotifier, onFailure func(dependentWorkspaceID string, err error)) *NotificationService {
	if dependents == nil {
		panic("contract: NewNotificationService: dependents repository must not be nil")
	}
	if notifier == nil {
		panic("contract: NewNotificationService: notifier must not be nil")
	}
	if onFailure == nil {
		onFailure = func(string, error) {}
	}
	return &NotificationService{dependents: dependents, notifier: notifier, onDeliveryFailure: onFailure}
}

// NotifyDependents delivers a NotificationPayload derived from c and result
// to every workspace registered as a dependent of c.ID. Only fires when
// result.Changed is true — RegistrationService's idempotent no-op path must
// never produce a phantom notification (CD-CONTRACT-B1 invariant respected
// here, not re-checked by callers). A delivery failure for one dependent is
// reported via onDeliveryFailure and does not prevent delivery to the rest.
func (s *NotificationService) NotifyDependents(ctx context.Context, c domain.Contract, result ChangeResult) error {
	if !result.Changed {
		return nil
	}
	deps, err := s.dependents.ListByContract(ctx, c.ID)
	if err != nil {
		return err
	}
	if len(deps) == 0 {
		return nil
	}
	base := NotificationPayload{
		ContractID:       c.ID,
		ContractType:     string(c.ContractType),
		OwnerWorkspaceID: c.OwnerWorkspaceID,
		OwnerDomain:      c.OwnerDomain,
		OldVersion:       result.OldVersion.String(),
		NewVersion:       result.NewVersion.String(),
		Breaking:         result.Breaking,
		VaultPath:        c.VaultPath,
	}
	for _, d := range deps {
		payload := base
		payload.DependentDomain = d.DependentDomain
		if err := s.notifier.Notify(ctx, d.DependentWorkspaceID, payload); err != nil {
			s.onDeliveryFailure(d.DependentWorkspaceID, err)
		}
	}
	return nil
}
