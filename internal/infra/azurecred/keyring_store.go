package azurecred

import (
	"fmt"
	"strings"

	"github.com/zalando/go-keyring"

	domain "github.com/samuraisatoshi/ukar/internal/domain/azurecred"
)

const keychainService = "ukar-core"

// KeyringStore implements CredentialStore using the OS keychain:
//   - macOS: Keychain (no CGO required — uses security CLI via exec)
//   - Linux: Secret Service API (libsecret)
//   - Windows: Credential Manager (wincred)
type KeyringStore struct{}

// NewKeyringStore constructs a KeyringStore.
func NewKeyringStore() *KeyringStore { return &KeyringStore{} }

// Get retrieves the stored value for account from the OS keychain.
// The value is trimmed to defend against accidentally stored leading/trailing whitespace.
func (s *KeyringStore) Get(account string) (string, error) {
	val, err := keyring.Get(keychainService, account)
	if err == keyring.ErrNotFound {
		return "", fmt.Errorf("%w: %s", domain.ErrStoreNotFound, account)
	}
	if err != nil {
		return "", fmt.Errorf("keyring get %q: %w", account, err)
	}
	return strings.TrimSpace(val), nil
}

// Set stores value under account in the OS keychain.
func (s *KeyringStore) Set(account string, value string) error {
	if err := keyring.Set(keychainService, account, value); err != nil {
		return fmt.Errorf("keyring set %q: %w", account, err)
	}
	return nil
}

// Delete removes the stored value for account from the OS keychain.
func (s *KeyringStore) Delete(account string) error {
	if err := keyring.Delete(keychainService, account); err != nil && err != keyring.ErrNotFound {
		return fmt.Errorf("keyring delete %q: %w", account, err)
	}
	return nil
}

// compile-time assertion.
var _ domain.CredentialStore = (*KeyringStore)(nil)
