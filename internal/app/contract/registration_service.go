// Package contract implements the EP-CONTRACT-GOV application services:
// idempotent registration (this file) and dependent notification
// (CD-CONTRACT-B2).
package contract

import (
	"context"
	"errors"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
)

// Hasher computes a stable content hash. Injected so RegistrationService is
// testable with a deterministic stub instead of a real hash function; the
// production wiring (CD-CONTRACT-D1) supplies sha256.
type Hasher func(content string) string

// ChangeResult reports the outcome of a Register call. Changed is false when
// the content_hash matched the existing contract exactly — a true no-op, not
// just "no error" (idempotency is the point, CD-CONTRACT-B1 scope doc).
type ChangeResult struct {
	Changed    bool
	OldVersion domain.SemVer
	NewVersion domain.SemVer
	Breaking   bool
}

// RegisterRequest carries everything an author supplies to register or
// update a canonical contract.
type RegisterRequest struct {
	ContractID       string
	ContractType     domain.ContractType
	OwnerWorkspaceID string
	// OwnerDomain is the feature/domain within OwnerWorkspaceID that produces
	// this contract (CD-CONTRACT-DOMAIN-REF). Unlike OwnerWorkspaceID, it is
	// mutable on an existing contract — a later Register with a different
	// OwnerDomain corrects/backfills it rather than being rejected, so
	// contracts registered before this field existed can be fixed.
	OwnerDomain  string
	VaultPath    string
	Content      string
	DeclaredBump domain.BumpSeverity
	Breaking     bool
	Notes        string
	// LinkedSymbolFQN optionally correlates this contract to a domain-map
	// symbol, consumed by the evolution gate (CD-CONTRACT-C1). Only applied
	// when non-empty, so callers may omit it without erasing a previously set
	// value.
	LinkedSymbolFQN string
	// RequiredEnv declares env keys per target service
	// (CD-CONTRACT-REQUIRED-ENV). It participates in the content hash (when
	// non-empty), so changing it is a CONTENT change: declared bump +
	// changelog + evolution gate all apply. Omitting it on re-register keeps
	// the stored declaration only if the hash still matches — an owner who
	// wants to CLEAR it must re-register with a content change.
	RequiredEnv map[string][]string
}

// RegistrationService implements the idempotent contract registration flow
// (EP-CONTRACT-GOV, CD-CONTRACT-B1).
type RegistrationService struct {
	repo   domain.ContractRepository
	clock  func() time.Time
	hasher Hasher
}

// NewRegistrationService constructs a RegistrationService. All three
// dependencies are mandatory — an invalid dependency is a fatal
// misconfiguration, not something to fail lazily on first use.
func NewRegistrationService(repo domain.ContractRepository, clock func() time.Time, hasher Hasher) *RegistrationService {
	if repo == nil {
		panic("contract: NewRegistrationService: repo must not be nil")
	}
	if clock == nil {
		panic("contract: NewRegistrationService: clock must not be nil")
	}
	if hasher == nil {
		panic("contract: NewRegistrationService: hasher must not be nil")
	}
	return &RegistrationService{repo: repo, clock: clock, hasher: hasher}
}

// Register creates a new contract or, when one already exists at
// req.ContractID, either no-ops (content unchanged, though LinkedSymbolFQN/
// VaultPath metadata may still be applied) or bumps its version (content
// changed). Only req.OwnerWorkspaceID matching the existing contract's owner
// may mutate it (ErrNotContractOwner otherwise).
//
// Concurrency caveat: two concurrent Register calls for the same
// ContractID with DIFFERENT content can both succeed if they declare
// different bump severities (e.g. one patch, one major) — the current
// SaveWithVersion guard (CD-CONTRACT-A3) only rejects a version that is not
// strictly greater than what is stored, not a stale read of the base
// version. This is a known gap tracked by CD-CONTRACT-B1-CAS; until that
// lands, callers issuing concurrent writes to the same contract may lose an
// update silently.
func (s *RegistrationService) Register(ctx context.Context, req RegisterRequest) (ChangeResult, error) {
	if req.Content == "" {
		return ChangeResult{}, domain.ErrEmptyContent
	}
	now := s.clock()

	existing, err := s.repo.Get(ctx, req.ContractID)
	notFound := errors.Is(err, domain.ErrNotFound)
	if err != nil && !notFound {
		return ChangeResult{}, err
	}

	// required_env resolution (CD-CONTRACT-REQUIRED-ENV): nil = field omitted
	// → inherit the stored declaration (a routine doc edit must not silently
	// clear it); an explicit empty map clears it — via the hash, i.e. with a
	// declared bump, changelog entry and evolution-gate coverage.
	re := domain.NormalizeRequiredEnv(req.RequiredEnv)
	if req.RequiredEnv == nil && !notFound {
		re = existing.RequiredEnv
	}
	hashInput := req.Content
	if canonical := domain.CanonicalRequiredEnv(re); canonical != "" {
		hashInput += "\n\x00required_env\x00" + canonical
	}
	hash := s.hasher(hashInput)

	if notFound {
		return s.registerNew(ctx, req, re, hash, now)
	}
	// Ownership authority is OwnerWorkspaceID alone — the real security
	// boundary (which workspace/session may write). OwnerDomain is a
	// correctable label under that same authority, not a second gate: a
	// contract registered before this field existed, or with the wrong
	// domain, is fixed by the SAME owner workspace re-registering with the
	// right OwnerDomain (see registerMetadataOnly/registerChange below) —
	// never rejected as ErrNotContractOwner for a domain mismatch alone.
	if req.OwnerWorkspaceID != existing.OwnerWorkspaceID {
		return ChangeResult{}, domain.ErrNotContractOwner
	}
	if existing.ContentHash == hash {
		return s.registerMetadataOnly(ctx, req, existing)
	}
	return s.registerChange(ctx, req, existing, re, hash, now)
}

func (s *RegistrationService) registerNew(ctx context.Context, req RegisterRequest, requiredEnv map[string][]string, hash string, now time.Time) (ChangeResult, error) {
	c, err := domain.NewContract(req.ContractID, req.ContractType, req.OwnerWorkspaceID, req.OwnerDomain, req.VaultPath, hash, now)
	if err != nil {
		return ChangeResult{}, err
	}
	if req.LinkedSymbolFQN != "" {
		c.LinkedSymbolFQN = req.LinkedSymbolFQN
	}
	c.RequiredEnv = requiredEnv
	entry := domain.ContractVersionEntry{
		ContractID: c.ID, Version: c.Version, ContentHash: c.ContentHash,
		Breaking: false, Notes: "initial registration", CreatedAt: now,
	}
	if err := s.repo.SaveWithVersion(ctx, c, entry); err != nil {
		return ChangeResult{}, err
	}
	return ChangeResult{Changed: true, NewVersion: c.Version, Breaking: false}, nil
}

// registerMetadataOnly handles the content-unchanged path. Idempotency is
// about content/version — LinkedSymbolFQN/VaultPath are metadata that may
// legitimately need to change (a symbol gets linked after the fact, a doc
// moves in the vault) without that being a content "version" at all. No
// history entry is recorded either way; ChangeResult.Changed reports the
// version perspective (always false here), not whether metadata moved.
func (s *RegistrationService) registerMetadataOnly(ctx context.Context, req RegisterRequest, existing domain.Contract) (ChangeResult, error) {
	dirty := false
	if req.LinkedSymbolFQN != "" && req.LinkedSymbolFQN != existing.LinkedSymbolFQN {
		existing.LinkedSymbolFQN = req.LinkedSymbolFQN
		dirty = true
	}
	if req.VaultPath != "" && req.VaultPath != existing.VaultPath {
		existing.VaultPath = req.VaultPath
		dirty = true
	}
	if req.OwnerDomain != "" && req.OwnerDomain != existing.OwnerDomain {
		existing.OwnerDomain = req.OwnerDomain
		dirty = true
	}
	if dirty {
		if err := s.repo.Save(ctx, existing); err != nil {
			return ChangeResult{}, err
		}
	}
	return ChangeResult{Changed: false, OldVersion: existing.Version, NewVersion: existing.Version}, nil
}

func (s *RegistrationService) registerChange(ctx context.Context, req RegisterRequest, existing domain.Contract, requiredEnv map[string][]string, hash string, now time.Time) (ChangeResult, error) {
	if !req.DeclaredBump.Valid() {
		return ChangeResult{}, domain.ErrInvalidBumpSeverity
	}
	oldVersion := existing.Version
	if err := existing.Bump(req.DeclaredBump, hash, now); err != nil {
		return ChangeResult{}, err
	}
	if req.LinkedSymbolFQN != "" {
		existing.LinkedSymbolFQN = req.LinkedSymbolFQN
	}
	if req.VaultPath != "" {
		existing.VaultPath = req.VaultPath
	}
	if req.OwnerDomain != "" {
		existing.OwnerDomain = req.OwnerDomain
	}
	existing.RequiredEnv = requiredEnv
	entry := domain.ContractVersionEntry{
		ContractID: existing.ID, Version: existing.Version, ContentHash: existing.ContentHash,
		Breaking: req.Breaking, Notes: req.Notes, CreatedAt: now,
	}
	// NOTE: concurrency window documented on Register's godoc — see
	// CD-CONTRACT-B1-CAS for the tracked fix.
	if err := s.repo.SaveWithVersion(ctx, existing, entry); err != nil {
		return ChangeResult{}, err
	}
	return ChangeResult{Changed: true, OldVersion: oldVersion, NewVersion: existing.Version, Breaking: req.Breaking}, nil
}
