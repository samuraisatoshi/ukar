package main

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// terminalRoutePrefixes are the routes that can open, read or type into a terminal (CD-WEB-MC-TERMINAL-PANEL):
// the PTY tools that MCP servers call, the browser terminal page and its API, and the console terminal API.
var terminalRoutePrefixes = []string{"/tools/terminal.", "/tools/pty.", "/ui/pty", "/ui/api/pty"}

// guardTerminalRoutes refuses anything but the user's own console on the terminal routes. The server listens on
// the loopback address without a token, so without this any web page the user opens (cross-site request) or any
// DNS-rebinding page could start a shell and type into it. Extra host names come from UKAR_CONSOLE_ALLOWED_HOSTS.
func guardTerminalRoutes(next http.Handler, addr string) http.Handler {
	return httpapi.NewConsoleGuard(next, httpapi.ConsoleGuardConfigFromEnv(addr, terminalRoutePrefixes))
}
