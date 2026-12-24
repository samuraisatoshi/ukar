// Package azurecred provides the application service for credential management.
package azurecred

import (
	"context"
	"fmt"

	domain "github.com/samuraisatoshi/ukar/internal/domain/azurecred"
)

// CredentialService orchestrates credential status, rotation, testing,
// and secure storage across all registered CredentialProvider adapters.
type CredentialService struct {
	providers map[domain.CredentialType]domain.CredentialProvider
	store     domain.CredentialStore
}

// NewCredentialService constructs a CredentialService with the given providers and store.
func NewCredentialService(providers map[domain.CredentialType]domain.CredentialProvider, store domain.CredentialStore) *CredentialService {
	return &CredentialService{providers: providers, store: store}
}

// Status returns the current credential status for the given type.
func (s *CredentialService) Status(ctx context.Context, credType domain.CredentialType) (domain.CredentialStatus, error) {
	p, err := s.provider(credType)
	if err != nil {
		return domain.CredentialStatus{}, err
	}
	return p.Status(ctx)
}

// Rotate initiates credential rotation for the given type.
func (s *CredentialService) Rotate(ctx context.Context, credType domain.CredentialType) (domain.RotateInstruction, error) {
	p, err := s.provider(credType)
	if err != nil {
		return domain.RotateInstruction{}, err
	}
	return p.Rotate(ctx)
}

// Test actively tests ADO/Azure connectivity for the given type.
func (s *CredentialService) Test(ctx context.Context, credType domain.CredentialType) (domain.TestResult, error) {
	p, err := s.provider(credType)
	if err != nil {
		return domain.TestResult{}, err
	}
	return p.Test(ctx)
}

// Store writes a credential value to the secure store and returns the masked value.
// The raw value must be zeroed by the caller after this call returns.
func (s *CredentialService) Store(account string, value string) (maskedValue string, err error) {
	if err := s.store.Set(account, value); err != nil {
		return "", fmt.Errorf("credential store: %w", err)
	}
	return domain.Mask(value), nil
}

func (s *CredentialService) provider(credType domain.CredentialType) (domain.CredentialProvider, error) {
	if _, ok := domain.ValidTypes[credType]; !ok {
		return nil, fmt.Errorf("%w: %q", domain.ErrUnknownType, credType)
	}
	p, ok := s.providers[credType]
	if !ok {
		return nil, fmt.Errorf("%w: %q", domain.ErrNotConfigured, credType)
	}
	return p, nil
}
