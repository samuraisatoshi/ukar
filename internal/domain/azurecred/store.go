package azurecred

import "errors"

// ErrStoreNotFound is returned by CredentialStore.Get when the account has no stored value.
var ErrStoreNotFound = errors.New("azurecred: credential not found in store")

// CredentialStore is the port for secure credential storage.
// Implementations must never log or return raw values.
// The service name ("ukar-core") is fixed at the implementation level.
type CredentialStore interface {
	// Get retrieves the stored value for account.
	// Returns ErrStoreNotFound if the account is not present.
	Get(account string) (string, error)
	// Set stores value under account, overwriting any existing entry.
	// Implementations must zero value from memory after writing when possible.
	Set(account string, value string) error
	// Delete removes the stored value for account.
	Delete(account string) error
}

// Account returns the canonical keychain account key for a credential.
//
//	PAT:  pat/{org}            e.g. pat/example-org
//	SSH:  ssh/{org}            e.g. ssh/example-org   (stores key file path)
//	MSAL: msal/access_token, msal/tenant_id, msal/client_id
func Account(credType CredentialType, qualifier string) string {
	return string(credType) + "/" + qualifier
}
