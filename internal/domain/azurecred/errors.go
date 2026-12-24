package azurecred

import "errors"

var (
	// ErrNotConfigured is returned when the required env var is not set.
	ErrNotConfigured = errors.New("azurecred: credential not configured — set the required env var")
	// ErrInvalidFormat is returned when the credential value has an unexpected format.
	ErrInvalidFormat = errors.New("azurecred: invalid credential format")
	// ErrExpired is returned when the credential has expired.
	ErrExpired = errors.New("azurecred: credential is expired")
	// ErrUnknownType is returned when an unsupported credential type is requested.
	ErrUnknownType = errors.New("azurecred: unknown credential type")
	// ErrConnectivity is returned when the ADO/Azure endpoint is unreachable.
	ErrConnectivity = errors.New("azurecred: connectivity check failed")
)
