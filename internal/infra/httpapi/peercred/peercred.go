// Package peercred extracts kernel-verified peer credentials (UID/PID) from a
// Unix domain socket connection and exposes them as the bootstrap trust anchor
// for local A2A identity re-issuance (EP-123 W1b, CD-1277).
//
// On the loopback TCP path there is no peer identity — any local process may
// connect — so the loopback bypass (httpapi.RequireToken) cannot authorize a
// credential bootstrap. A Unix domain socket lets the kernel report the
// connecting process's UID/PID, which cannot be forged by the peer. The same
// AuthorizeBootstrap contract is satisfied on the LAN by an mTLS client cert
// (EP-123 W4) — callers depend on the contract, not on how the peer was proven.
package peercred

import (
	"context"
	"net"
	"net/http"
)

// PeerCred holds the kernel-reported identity of a Unix-socket peer (OK/UID/PID)
// or, on a cross-IP mTLS connection, the verified client-certificate identity
// (CertVerified/Identity). Both are anchors that AuthorizeBootstrap accepts —
// the local UDS anchor (EP-123 W1b) and the remote mTLS anchor (EP-123 W4).
// OK is false when the connection is not a Unix socket; CertVerified is false
// when there is no verified client certificate.
type PeerCred struct {
	UID int
	PID int
	OK  bool
	// CertVerified is true when the peer presented a client certificate that
	// chained to the configured client CA (mTLS). Identity is that cert's CN.
	CertVerified bool
	Identity     string
}

type ctxKey struct{}

// WithContext returns a child context carrying pc. Used by the server's
// ConnContext hook so downstream handlers can read the peer identity.
func WithContext(ctx context.Context, pc PeerCred) context.Context {
	return context.WithValue(ctx, ctxKey{}, pc)
}

// FromContext returns the PeerCred stored by WithContext. The zero value
// (OK=false) is returned when none is present — i.e. the request did not arrive
// over an authenticated Unix socket.
func FromContext(ctx context.Context) PeerCred {
	pc, _ := ctx.Value(ctxKey{}).(PeerCred)
	return pc
}

// FromConn extracts peer credentials from c when it is a *net.UnixConn. For any
// other connection type it returns PeerCred{OK: false} — never an error — so the
// caller (ConnContext) treats non-UDS connections as simply unauthenticated.
func FromConn(c net.Conn) PeerCred {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return PeerCred{}
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return PeerCred{}
	}
	var pc PeerCred
	// Control runs fn with the underlying fd; errctl is non-nil only when the fd
	// could not be accessed, in which case pc stays OK=false.
	if errctl := raw.Control(func(fd uintptr) {
		pc = credFromFD(fd)
	}); errctl != nil {
		return PeerCred{}
	}
	return pc
}

// AuthorizeBootstrap reports whether the request's peer is permitted to bootstrap
// or re-issue a durable identity credential. It accepts either anchor:
//   - local UDS: peer credentials whose UID equals the fleet-owner UID (W1b);
//   - remote mTLS: a verified client certificate (W4) — the CA trust is the
//     anchor, so the specific CN is not re-checked here.
// A loopback-TCP request carries neither and is refused.
func AuthorizeBootstrap(ctx context.Context, expectedUID int) bool {
	pc := FromContext(ctx)
	if pc.CertVerified {
		return true
	}
	return pc.OK && pc.UID == expectedUID
}

// StampTLSIdentity is middleware that, for a request arriving over mTLS with a
// verified client-certificate chain, stamps the cert identity onto the request
// context so AuthorizeBootstrap accepts the remote anchor (EP-123 W4). Plain
// (non-TLS, loopback, or UDS) requests pass through untouched.
func StampTLSIdentity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil && len(r.TLS.VerifiedChains) > 0 && len(r.TLS.PeerCertificates) > 0 {
			leaf := r.TLS.PeerCertificates[0]
			pc := FromContext(r.Context())
			pc.CertVerified = true
			pc.Identity = leaf.Subject.CommonName
			r = r.WithContext(WithContext(r.Context(), pc))
		}
		next.ServeHTTP(w, r)
	})
}
