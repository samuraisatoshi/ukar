package agentregistry

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"time"

	domainagent "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// DefaultCredentialRotation bounds how long an identity credential stays valid
// before it must be re-issued. It is deliberately long: a same-machine restart
// reuses the owner's cached secret, so rotation only caps staleness, not the
// normal reactivation path.
const DefaultCredentialRotation = 30 * 24 * time.Hour

// IdentityCredentialService mints, persists, and verifies the durable credential
// of an A2A identity (workspace, alias) — the secret the envelope HMAC will be
// keyed on (EP-123 W2) and that authenticates roster announce/iam. Only the hash
// is stored; the plaintext is handed to the owner once at issue time (delivered
// over the peercred-authenticated channel, CD-1277).
type IdentityCredentialService struct {
	store    domainagent.IdentitySecretStore
	now      func() time.Time
	rotation time.Duration
	// randBytes is injectable so tests get deterministic secrets; production uses
	// crypto/rand.
	randBytes func(n int) ([]byte, error)
}

// NewIdentityCredentialService constructs the service. rotation<=0 uses the
// default; clock nil uses time.Now.
func NewIdentityCredentialService(store domainagent.IdentitySecretStore, clock func() time.Time, rotation time.Duration) *IdentityCredentialService {
	if clock == nil {
		clock = time.Now
	}
	if rotation <= 0 {
		rotation = DefaultCredentialRotation
	}
	return &IdentityCredentialService{
		store:     store,
		now:       clock,
		rotation:  rotation,
		randBytes: cryptoRandBytes,
	}
}

func cryptoRandBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

func hashSecret(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))
	return hex.EncodeToString(sum[:])
}

// Issue mints a fresh crypto-random secret for (workspaceID, alias), persists its
// hash with a rotation deadline, and returns the plaintext exactly once plus the
// stored record (for its RotatesAt). Any prior secret for the identity is
// overwritten (rotation): the caller becomes the sole holder. The workspace is
// normalized so casing variants map to one identity.
func (s *IdentityCredentialService) Issue(ctx context.Context, workspaceID, alias string) (string, domainagent.IdentitySecret, error) {
	ws := NormalizeWorkspace(workspaceID)
	if ws == "" || alias == "" {
		return "", domainagent.IdentitySecret{}, fmt.Errorf("identity credential: workspace and alias are required")
	}
	raw, err := s.randBytes(32)
	if err != nil {
		return "", domainagent.IdentitySecret{}, fmt.Errorf("identity credential: generate secret: %w", err)
	}
	plaintext := base64.RawURLEncoding.EncodeToString(raw)
	now := s.now()
	rec := domainagent.IdentitySecret{
		WorkspaceID: ws,
		Alias:       alias,
		SecretHash:  hashSecret(plaintext),
		IssuedAt:    now,
		RotatesAt:   now.Add(s.rotation),
	}
	if err := s.store.Put(ctx, rec); err != nil {
		return "", domainagent.IdentitySecret{}, fmt.Errorf("identity credential: persist: %w", err)
	}
	return plaintext, rec, nil
}

// HasCredential reports whether a credential exists for (workspaceID, alias),
// regardless of expiry. The gate uses it to distinguish a brand-new identity
// (bootstrap-allowed) from an established one (secret required).
func (s *IdentityCredentialService) HasCredential(ctx context.Context, workspaceID, alias string) (bool, error) {
	ws := NormalizeWorkspace(workspaceID)
	_, err := s.store.Get(ctx, ws, alias)
	if err != nil {
		if err == domainagent.ErrIdentitySecretNotFound {
			return false, nil
		}
		return false, fmt.Errorf("identity credential: has: %w", err)
	}
	return true, nil
}

// Verify reports whether secret matches the stored, non-expired credential for
// (workspaceID, alias). A missing credential yields (false, nil) — absence is not
// an error, it is simply unauthenticated. The comparison is constant-time.
func (s *IdentityCredentialService) Verify(ctx context.Context, workspaceID, alias, secret string) (bool, error) {
	ws := NormalizeWorkspace(workspaceID)
	rec, err := s.store.Get(ctx, ws, alias)
	if err != nil {
		if err == domainagent.ErrIdentitySecretNotFound {
			return false, nil
		}
		return false, fmt.Errorf("identity credential: load: %w", err)
	}
	if rec.Expired(s.now()) {
		return false, nil
	}
	got := hashSecret(secret)
	return subtle.ConstantTimeCompare([]byte(got), []byte(rec.SecretHash)) == 1, nil
}
