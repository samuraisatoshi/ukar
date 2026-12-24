package azurecred

import (
	"fmt"
	"os"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/azurecred"
)

// envVarMap maps account prefixes/exact keys to environment variable names.
// Used by EnvVarStore for CI/CD headless environments.
var envVarMap = []envVarEntry{
	{prefix: "pat/", envVar: "AZURE_DEVOPS_PAT"},
	{prefix: "ssh/", envVar: "UKAR_SSH_KEY_PATH"},
	{exact: "msal/access_token", envVar: "AZURE_ACCESS_TOKEN"},
	{exact: "msal/tenant_id", envVar: "AZURE_TENANT_ID"},
	{exact: "msal/client_id", envVar: "AZURE_CLIENT_ID"},
}

type envVarEntry struct {
	prefix string // match if account has this prefix
	exact  string // match if account equals this exactly
	envVar string // env var to read
}

// EnvVarStore implements CredentialStore by reading environment variables.
// Activated via UKAR_CREDENTIAL_BACKEND=env for CI/CD pipelines where
// an interactive keychain is unavailable.
//
// Set and Delete are no-ops — env vars are read-only from this store's
// perspective; they must be injected by the pipeline configuration.
type EnvVarStore struct{}

// NewEnvVarStore constructs an EnvVarStore.
func NewEnvVarStore() *EnvVarStore { return &EnvVarStore{} }

// Get reads the env var mapped to account.
func (s *EnvVarStore) Get(account string) (string, error) {
	envVar := s.resolve(account)
	if envVar == "" {
		return "", fmt.Errorf("%w: no env var mapping for account %q", domain.ErrStoreNotFound, account)
	}
	val := os.Getenv(envVar)
	if val == "" {
		return "", fmt.Errorf("%w: env var %s is not set", domain.ErrStoreNotFound, envVar)
	}
	return val, nil
}

// Set is not supported in EnvVarStore — env vars are injected by the pipeline.
func (s *EnvVarStore) Set(account string, _ string) error {
	return fmt.Errorf("envvar store: Set not supported for %q — configure %s in your pipeline", account, s.resolve(account))
}

// Delete is not supported in EnvVarStore.
func (s *EnvVarStore) Delete(account string) error {
	return fmt.Errorf("envvar store: Delete not supported for %q", account)
}

func (s *EnvVarStore) resolve(account string) string {
	for _, e := range envVarMap {
		if e.exact != "" && account == e.exact {
			return e.envVar
		}
		if e.prefix != "" && strings.HasPrefix(account, e.prefix) {
			return e.envVar
		}
	}
	return ""
}

// compile-time assertion.
var _ domain.CredentialStore = (*EnvVarStore)(nil)
