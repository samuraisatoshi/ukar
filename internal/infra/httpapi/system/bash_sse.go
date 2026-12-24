package syshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"bufio"
	"context"
	"io"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Timeout bounds for command execution. A request may shorten the window via
// the ?timeout=<seconds> query parameter, but never exceed maxBashTimeout.
const (
	defaultBashTimeout = 5 * time.Minute
	maxBashTimeout     = 30 * time.Minute
)

// BashSSEHandler executes a shell command in the workspace and streams its
// combined stdout/stderr to the client as Server-Sent Events:
//
//	GET /workspace/bash?cmd=<command>&timeout=<seconds>
//
// Every output line passes through SanitizeOutput before publish, so secrets
// never cross the wire (OWASP A09/CWE-532). The stream closes when the process
// exits, the timeout elapses, or the client disconnects (request context
// cancelled). The timeout (default 5m, capped at 30m) bounds execution and its
// expiry kills the process via exec.CommandContext. Bearer-token auth is
// enforced upstream by the RequireToken middleware.
//
// MVP note: a real PTY is a future hollow; io.Pipe carrying the command's
// stdout/stderr is sufficient for line-oriented streaming today.
func BashSSEHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cmdStr := strings.TrimSpace(r.URL.Query().Get("cmd"))
		if cmdStr == "" {
			httputil.WriteError(w, http.StatusBadRequest, "cmd is required")
			return
		}

		flusher, ok := w.(http.Flusher)
		if !ok {
			httputil.WriteError(w, http.StatusInternalServerError, "streaming unsupported")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), parseTimeout(r.URL.Query().Get("timeout")))
		defer cancel()

		// The login shell lets pipelines/globs behave as a user expects. The
		// endpoint is auth-gated (RequireToken); it is not exposed to untrusted
		// callers, so -c on the raw string is acceptable here.
		cmd := exec.CommandContext(ctx, "/bin/sh", "-c", cmdStr)
		pr, pw := io.Pipe()
		cmd.Stdout = pw
		cmd.Stderr = pw

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		if err := cmd.Start(); err != nil {
			writeSSE(w, flusher, "error: failed to start command")
			return
		}

		// Closing the pipe writer once the process exits unblocks the scanner
		// with EOF. The exit error is intentionally ignored: a non-zero exit is
		// a normal command outcome whose output has already been streamed.
		go func() {
			_ = cmd.Wait()
			_ = pw.Close()
		}()

		scanner := bufio.NewScanner(pr)
		for scanner.Scan() {
			if !writeSSE(w, flusher, SanitizeOutput(scanner.Text())) {
				return // client disconnected; defer cancel() kills the process
			}
		}
	}
}

// writeSSE emits one sanitised line as an SSE "data:" frame and flushes it,
// reporting whether the write succeeded (a failed write means the client is
// gone).
func writeSSE(w http.ResponseWriter, flusher http.Flusher, line string) bool {
	if _, err := w.Write([]byte("data: " + line + "\n\n")); err != nil {
		return false
	}
	flusher.Flush()
	return true
}

// parseTimeout resolves the ?timeout=<seconds> parameter to a duration, falling
// back to the default for blank/invalid values and clamping to the maximum.
func parseTimeout(raw string) time.Duration {
	if raw == "" {
		return defaultBashTimeout
	}
	secs, err := strconv.Atoi(raw)
	if err != nil || secs <= 0 {
		return defaultBashTimeout
	}
	if d := time.Duration(secs) * time.Second; d <= maxBashTimeout {
		return d
	}
	return maxBashTimeout
}
