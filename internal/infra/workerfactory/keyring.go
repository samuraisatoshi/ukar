package workerfactory

import (
	"errors"
	"fmt"
	"strings"

	"github.com/zalando/go-keyring"

	domain "github.com/samuraisatoshi/ukar/internal/domain/workerfactory"
)

const keyringService = "ukar-core"

// KeyringSecretStore stores worker factory API keys strictly in the OS keyring
// (macOS Keychain via security CLI with CGO_ENABLED=0, Linux Secret Service,
// Windows Credential Manager). Keys are never written to PostgreSQL or logs.
type KeyringSecretStore struct{}

// NewKeyringSecretStore constructs an OS-keyring-backed SecretStorePort.
func NewKeyringSecretStore() *KeyringSecretStore { return &KeyringSecretStore{} }

func accountFor(id domain.FactoryID) string {
	return "workerfactory:" + strings.ToLower(strings.TrimSpace(string(id))) + ":api_key"
}

func (s *KeyringSecretStore) Get(id domain.FactoryID) (string, error) {
	val, err := keyring.Get(keyringService, accountFor(id))
	if errors.Is(err, keyring.ErrNotFound) {
		return "", fmt.Errorf("%w: %s", domain.ErrSecretNotFound, id)
	}
	if err != nil {
		return "", fmt.Errorf("keyring get %s: %w", id, err)
	}
	return strings.TrimSpace(val), nil
}

func (s *KeyringSecretStore) Set(id domain.FactoryID, apiKey string) error {
	trimmed := strings.TrimSpace(apiKey)
	if trimmed == "" {
		return fmt.Errorf("workerfactory: api key must not be empty")
	}
	if err := keyring.Set(keyringService, accountFor(id), trimmed); err != nil {
		return fmt.Errorf("keyring set %s: %w", id, err)
	}
	return nil
}

func (s *KeyringSecretStore) Delete(id domain.FactoryID) error {
	if err := keyring.Delete(keyringService, accountFor(id)); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return fmt.Errorf("keyring delete %s: %w", id, err)
	}
	return nil
}

var _ domain.SecretStorePort = (*KeyringSecretStore)(nil)
