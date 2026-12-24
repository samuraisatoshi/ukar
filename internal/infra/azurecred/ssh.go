package azurecred

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"fmt"
	"os"
	"time"

	"golang.org/x/crypto/ssh"

	domain "github.com/samuraisatoshi/ukar/internal/domain/azurecred"
)

// SSHAdapter manages RSA SSH keys for Azure DevOps authentication.
// ADO supports only RSA (rsa-sha2-256 / rsa-sha2-512); ED25519 is not supported.
// The key file path is stored in CredentialStore under ssh/{org}.
// Private key content is NEVER included in any output or log.
type SSHAdapter struct {
	org   string
	store domain.CredentialStore
}

// NewSSHAdapter constructs an SSHAdapter.
func NewSSHAdapter(org string, store domain.CredentialStore) *SSHAdapter {
	return &SSHAdapter{org: org, store: store}
}

// Status checks whether the configured SSH key exists and has a valid format.
func (a *SSHAdapter) Status(_ context.Context) (domain.CredentialStatus, error) {
	keyPath, err := a.keyPath()
	if err != nil {
		return domain.CredentialStatus{
			Type: domain.CredentialTypeSSH, Valid: false,
			MaskedValue: "(not configured)",
			Message:     "no SSH key path stored — use Settings → Credentials to configure",
		}, nil
	}

	raw, err := os.ReadFile(keyPath)
	if err != nil {
		return domain.CredentialStatus{
			Type: domain.CredentialTypeSSH, Valid: false,
			MaskedValue: "(file not found)",
			Message:     "key file not found at " + keyPath,
		}, nil
	}

	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		return domain.CredentialStatus{
			Type: domain.CredentialTypeSSH, Valid: false,
			MaskedValue: "(invalid)",
			Message:     "key file is not a valid SSH private key",
		}, nil
	}

	fingerprint := ssh.FingerprintSHA256(signer.PublicKey())

	return domain.CredentialStatus{
		Type:        domain.CredentialTypeSSH,
		Valid:       true,
		MaskedValue: fingerprint, // fingerprint is safe to display
		Message:     "RSA key found: " + fingerprint,
	}, nil
}

// Rotate generates a new RSA-4096 key pair and writes it to the configured path.
// Returns the public key for the user to register with ADO.
// The private key is written to disk and NEVER returned in the response.
func (a *SSHAdapter) Rotate(_ context.Context) (domain.RotateInstruction, error) {
	keyPath, err := a.keyPath()
	if err != nil {
		return domain.RotateInstruction{}, domain.ErrNotConfigured
	}

	// ADO requires RSA (rsa-sha2-256 or rsa-sha2-512); ED25519 is not supported.
	priv, err := rsa.GenerateKey(rand.Reader, 4096)
	if err != nil {
		return domain.RotateInstruction{}, fmt.Errorf("ssh: generate RSA key: %w", err)
	}

	// Marshal private key as OpenSSH PEM — never logged or returned.
	privPEM, err := ssh.MarshalPrivateKey(priv, "ukar-generated")
	if err != nil {
		return domain.RotateInstruction{}, fmt.Errorf("ssh: marshal private key: %w", err)
	}
	privBytes := pem.EncodeToMemory(privPEM)
	if err := os.WriteFile(keyPath, privBytes, 0600); err != nil {
		return domain.RotateInstruction{}, fmt.Errorf("ssh: write private key: %w", err)
	}

	// Marshal public key in OpenSSH authorized_keys format — safe to expose.
	sshPub, err := ssh.NewPublicKey(&priv.PublicKey)
	if err != nil {
		return domain.RotateInstruction{}, fmt.Errorf("ssh: marshal public key: %w", err)
	}
	pubKeyStr := string(ssh.MarshalAuthorizedKey(sshPub))

	return domain.RotateInstruction{
		Type:      domain.CredentialTypeSSH,
		PublicKey: pubKeyStr,
		Message: fmt.Sprintf(
			"New RSA-4096 key written to %s (mode 0600). "+
				"Register the public_key above in ADO org %s: User Settings → SSH public keys. "+
				"The private key is on disk only — never transmitted.",
			keyPath, a.org,
		),
	}, nil
}

// Test validates the key format and fingerprint.
func (a *SSHAdapter) Test(ctx context.Context) (domain.TestResult, error) {
	start := time.Now()
	status, err := a.Status(ctx)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return domain.TestResult{Type: domain.CredentialTypeSSH, OK: false, LatencyMs: latency, Message: err.Error()}, nil
	}
	return domain.TestResult{
		Type:      domain.CredentialTypeSSH,
		OK:        status.Valid,
		LatencyMs: latency,
		Message:   status.Message,
	}, nil
}

func (a *SSHAdapter) keyPath() (string, error) {
	return a.store.Get(domain.Account(domain.CredentialTypeSSH, a.org))
}

// compile-time assertion.
var _ domain.CredentialProvider = (*SSHAdapter)(nil)
