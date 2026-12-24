package azurecred

import (
	"fmt"
	"os"

	domain "github.com/samuraisatoshi/ukar/internal/domain/azurecred"
)

// NewStore returns the appropriate CredentialStore based on UKAR_CREDENTIAL_BACKEND:
//   - "env"     → EnvVarStore (CI/CD headless pipelines)
//   - ""        → KeyringStore (default — OS keychain)
//   - anything else → fatal error (unknown backend is a configuration mistake)
func NewStore() (domain.CredentialStore, error) {
	backend := os.Getenv("UKAR_CREDENTIAL_BACKEND")
	switch backend {
	case "":
		return NewKeyringStore(), nil
	case "env":
		return NewEnvVarStore(), nil
	default:
		return nil, fmt.Errorf("azurecred: unknown credential backend %q — valid values: env (or unset for OS keychain)", backend)
	}
}
