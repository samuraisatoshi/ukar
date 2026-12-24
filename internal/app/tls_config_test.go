package app

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeSelfSigned writes a self-signed cert+key PEM pair to dir and returns their
// paths — enough to exercise TLSConfigFromEnv's loading (not a real CA chain).
func writeSelfSigned(t *testing.T, dir string) (certPath, keyPath string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("genkey: %v", err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test-node"},
		NotBefore:    time.Unix(1_700_000_000, 0),
		NotAfter:     time.Unix(1_900_000_000, 0),
		IsCA:         true,
		KeyUsage:     x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("createcert: %v", err)
	}
	certPath = filepath.Join(dir, "cert.pem")
	keyPath = filepath.Join(dir, "key.pem")

	certOut, _ := os.Create(certPath)
	_ = pem.Encode(certOut, &pem.Block{Type: "CERTIFICATE", Bytes: der})
	certOut.Close()

	keyDER, _ := x509.MarshalECPrivateKey(key)
	keyOut, _ := os.Create(keyPath)
	_ = pem.Encode(keyOut, &pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	keyOut.Close()
	return certPath, keyPath
}

// CD-1275 AC1: unset env → no TLS (nil, nil) — localhost behavior unchanged.
func TestTLSConfigFromEnv_UnsetIsNil(t *testing.T) {
	os.Unsetenv("UKAR_TLS_CERT")
	os.Unsetenv("UKAR_TLS_KEY")
	os.Unsetenv("UKAR_TLS_CLIENT_CA")
	cfg, err := TLSConfigFromEnv()
	if err != nil || cfg != nil {
		t.Fatalf("unset env must yield (nil, nil), got cfg=%v err=%v", cfg, err)
	}
}

// CD-1275 AC1: a partial config fails fast rather than silently downgrading.
func TestTLSConfigFromEnv_PartialErrors(t *testing.T) {
	dir := t.TempDir()
	cert, key := writeSelfSigned(t, dir)
	t.Setenv("UKAR_TLS_CERT", cert)
	t.Setenv("UKAR_TLS_KEY", key)
	os.Unsetenv("UKAR_TLS_CLIENT_CA") // missing CA → partial
	if _, err := TLSConfigFromEnv(); err == nil {
		t.Fatal("partial mTLS config must error")
	}
}

// CD-1275 AC1/AC5: full config builds a mutual-TLS server that requires+verifies
// client certificates.
func TestTLSConfigFromEnv_FullBuildsMutualTLS(t *testing.T) {
	dir := t.TempDir()
	cert, key := writeSelfSigned(t, dir)
	t.Setenv("UKAR_TLS_CERT", cert)
	t.Setenv("UKAR_TLS_KEY", key)
	t.Setenv("UKAR_TLS_CLIENT_CA", cert) // reuse as client CA for the test

	cfg, err := TLSConfigFromEnv()
	if err != nil {
		t.Fatalf("full config must build, got %v", err)
	}
	if cfg == nil {
		t.Fatal("full config must be non-nil")
	}
	if cfg.ClientAuth != tls.RequireAndVerifyClientCert {
		t.Fatalf("must require+verify client certs, got %v", cfg.ClientAuth)
	}
	if cfg.ClientCAs == nil || len(cfg.Certificates) != 1 {
		t.Fatal("must load server cert and client CA pool")
	}
	if cfg.MinVersion < tls.VersionTLS12 {
		t.Fatal("must enforce TLS 1.2+")
	}
}
