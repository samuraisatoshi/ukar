package depapp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// ManifestChange is one audited change of a manifest (CD-DEPLOY-MANIFEST-SET-SA).
// Before and After hold the changed part only, as JSON.
type ManifestChange struct {
	WorkspaceID string
	Service     string
	Env         string
	Op          string
	Before      json.RawMessage
	After       json.RawMessage
	Actor       string
	// Workload is the workload_type of the manifest. The adapter needs it to find the entity of the service.
	Workload string
}

// ManifestChangeLog is the port of the audit trail of manifest changes. The
// adapter writes to the existing audit trail of the graph, so the change adds
// no table. A change that cannot be recorded must not be applied: the caller
// checks that a writer is wired before it changes a manifest.
type ManifestChangeLog interface {
	RecordManifestChange(ctx context.Context, c ManifestChange) error
}

// accountsJSON is the shape of Before and After for an account change.
type accountsJSON struct {
	ServiceAccounts []string `json:"service_accounts"`
}

// AccountChangeRecord builds the audit entry of an account change: the op, the
// service, the env, the old list, the new list and the actor.
func AccountChangeRecord(workspaceID, service string, env deploy.Env, op AccountOp, ch deploy.AccountChange, actor string) (ManifestChange, error) {
	before, err := json.Marshal(accountsJSON{ServiceAccounts: ch.Before})
	if err != nil {
		return ManifestChange{}, fmt.Errorf("depapp: encode the old account list: %w", err)
	}
	after, err := json.Marshal(accountsJSON{ServiceAccounts: ch.After})
	if err != nil {
		return ManifestChange{}, fmt.Errorf("depapp: encode the new account list: %w", err)
	}
	return ManifestChange{
		WorkspaceID: workspaceID, Service: service, Env: string(env), Op: string(op),
		Before: before, After: after, Actor: actor,
	}, nil
}
