package app

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"strings"
)

// TLSConfigFromEnv builds a mutual-TLS server config for cross-IP A2A (EP-123
// W4, CD-1275) when all three of UKAR_TLS_CERT, UKAR_TLS_KEY and UKAR_TLS_CLIENT_CA
// are set. It requires and verifies a client certificate that chains to the
// given client CA — so a remote peer proves node identity cryptographically and
// the transport is encrypted (LAN traffic is otherwise sniffable). Returns
// (nil, nil) when the vars are unset: no TLS, localhost/loopback behavior is
// exactly as before. Returns an error if partially configured or files are bad,
// so a misconfiguration fails fast instead of silently downgrading.
func TLSConfigFromEnv() (*tls.Config, error) {
	cert := strings.TrimSpace(os.Getenv("UKAR_TLS_CERT"))
	key := strings.TrimSpace(os.Getenv("UKAR_TLS_KEY"))
	clientCA := strings.TrimSpace(os.Getenv("UKAR_TLS_CLIENT_CA"))

	if cert == "" && key == "" && clientCA == "" {
		return nil, nil // TLS not configured — unchanged behavior
	}
	if cert == "" || key == "" || clientCA == "" {
		return nil, fmt.Errorf("mTLS partially configured: UKAR_TLS_CERT, UKAR_TLS_KEY and UKAR_TLS_CLIENT_CA must all be set")
	}

	serverCert, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		return nil, fmt.Errorf("mTLS: load server keypair: %w", err)
	}
	caPEM, err := os.ReadFile(clientCA)
	if err != nil {
		return nil, fmt.Errorf("mTLS: read client CA: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("mTLS: client CA file contains no valid certificates")
	}
	return &tls.Config{
		Certificates: []tls.Certificate{serverCert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    pool,
		MinVersion:   tls.VersionTLS12,
	}, nil
}
