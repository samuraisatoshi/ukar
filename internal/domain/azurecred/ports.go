package azurecred

import "context"

// CredentialProvider is the port that each auth adapter must implement.
// Implementations live in internal/infra/azurecred/.
type CredentialProvider interface {
	// Status checks validity without exposing the raw credential value.
	Status(ctx context.Context) (CredentialStatus, error)
	// Rotate initiates credential rotation and returns user-facing instructions.
	Rotate(ctx context.Context) (RotateInstruction, error)
	// Test actively verifies ADO/Azure connectivity and measures latency.
	Test(ctx context.Context) (TestResult, error)
}
