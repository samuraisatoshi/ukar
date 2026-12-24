package agentregistry

import (
	"context"
	"errors"
	"time"
)

// ErrIdentitySecretNotFound is returned by IdentitySecretStore.Get when no
// credential exists yet for the (workspace, alias) identity.
var ErrIdentitySecretNotFound = errors.New("identity secret not found")

// IdentitySecret is the durable credential of an A2A identity (EP-123 W1,
// CD-1272). It is keyed by the restart-invariant identity (WorkspaceID, Alias),
// NOT by session_id — a session restart reclaims the same identity and its
// credential instead of minting a throwaway one. Only the SHA-256 hash of the
// secret is persisted; the plaintext is returned to the owner once at issue time
// and never stored at rest.
type IdentitySecret struct {
	WorkspaceID string
	Alias       string
	SecretHash  string // hex-encoded sha256 of the plaintext secret
	IssuedAt    time.Time
	RotatesAt   time.Time // after this instant the secret is expired and must be re-issued
}

// Expired reports whether the secret is past its rotation deadline as of now.
func (s IdentitySecret) Expired(now time.Time) bool {
	return !now.Before(s.RotatesAt)
}

// IdentitySecretStore is the durable backing for identity credentials. The
// Postgres adapter persists only the hash; a nil store leaves credential
// issuance unavailable (the composition root wires the real store).
type IdentitySecretStore interface {
	// Get returns the stored credential for (workspaceID, alias) or
	// ErrIdentitySecretNotFound when none exists.
	Get(ctx context.Context, workspaceID, alias string) (IdentitySecret, error)
	// Put upserts the credential (one row per identity — a rotation overwrites).
	Put(ctx context.Context, s IdentitySecret) error
	// Delete removes the credential for (workspaceID, alias). Idempotent.
	Delete(ctx context.Context, workspaceID, alias string) error
}
