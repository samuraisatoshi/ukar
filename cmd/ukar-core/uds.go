package main

import (
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// udsPath resolves the Unix domain socket path for the authenticated A2A
// identity channel (EP-123 W1b). UKAR_UDS_PATH overrides; the default lives
// under ~/.ukar so it shares the fleet-owner's private config dir. An empty
// result disables the UDS listener (the TCP loopback path is unaffected).
func udsPath() string {
	if p := strings.TrimSpace(os.Getenv("UKAR_UDS_PATH")); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".ukar", "ukar-core.sock")
}

// startUnixListener serves srv's handler over a Unix domain socket in addition
// to its TCP bind, so local peers can be authenticated by kernel-reported
// credentials (peercred). It is best-effort: a failure to bind the socket logs
// and returns a nil cleanup without aborting startup — the TCP path remains the
// primary transport. The returned cleanup removes the socket file on shutdown.
func startUnixListener(srv *http.Server, path string, logger *slog.Logger) func() {
	if path == "" {
		return func() {}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		logger.Warn("uds: cannot create socket dir — UDS channel disabled", "path", path, "err", err)
		return func() {}
	}
	// A stale socket from an unclean shutdown blocks bind; remove it first.
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		logger.Warn("uds: cannot remove stale socket — UDS channel disabled", "path", path, "err", err)
		return func() {}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		logger.Warn("uds: listen failed — UDS channel disabled", "path", path, "err", err)
		return func() {}
	}
	// 0600: only the fleet-owner UID may connect — defence in depth alongside
	// the peercred check (the socket itself is not the anchor, the UID is).
	if err := os.Chmod(path, 0o600); err != nil {
		logger.Warn("uds: chmod failed", "path", path, "err", err)
	}
	go func() {
		logger.Info("ukar-core UDS channel listening", "path", path)
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			logger.Error("uds serve error", "err", err)
		}
	}()
	return func() { _ = os.Remove(path) }
}
