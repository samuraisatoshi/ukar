package peercred

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// CD-1275 AC2: AuthorizeBootstrap accepts a verified mTLS client cert as an
// anchor, in addition to the local peercred UID.
func TestAuthorizeBootstrap_AcceptsVerifiedCert(t *testing.T) {
	// Cert-verified context (as StampTLSIdentity would produce) — authorized even
	// though there is no peercred UID.
	certCtx := WithContext(context.Background(), PeerCred{CertVerified: true, Identity: "node-a"})
	if !AuthorizeBootstrap(certCtx, os.Getuid()) {
		t.Fatal("a verified client cert must authorize bootstrap")
	}
	// No anchor at all (loopback TCP) → refused.
	if AuthorizeBootstrap(context.Background(), os.Getuid()) {
		t.Fatal("no anchor must be refused")
	}
}

// CD-1275 AC3: the StampTLSIdentity middleware records the client-cert identity
// on the request context when the TLS chain is verified.
func TestStampTLSIdentity_RecordsCertIdentity(t *testing.T) {
	var got PeerCred
	h := StampTLSIdentity(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = FromContext(r.Context())
	}))

	// Simulate a request that arrived over verified mTLS.
	leaf := &x509.Certificate{Subject: pkix.Name{CommonName: "node-b"}}
	req := httptest.NewRequest(http.MethodPost, "/tools/agent.credential-bootstrap", nil)
	req.TLS = &tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{leaf},
		VerifiedChains:   [][]*x509.Certificate{{leaf}},
	}
	h.ServeHTTP(httptest.NewRecorder(), req)

	if !got.CertVerified || got.Identity != "node-b" {
		t.Fatalf("middleware must stamp verified cert identity, got %+v", got)
	}
	if !AuthorizeBootstrap(WithContext(context.Background(), got), os.Getuid()) {
		t.Fatal("stamped cert identity must authorize bootstrap")
	}
}

// CD-1275 AC4: a plain (non-TLS) request is untouched — localhost/loopback
// behavior is unchanged.
func TestStampTLSIdentity_NonTLSPassthrough(t *testing.T) {
	var got PeerCred
	h := StampTLSIdentity(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = FromContext(r.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/health", nil) // req.TLS == nil
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got.CertVerified {
		t.Fatal("non-TLS request must not be marked cert-verified")
	}
}
