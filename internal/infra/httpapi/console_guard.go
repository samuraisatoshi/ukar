package httpapi

import (
	"net"
	"net/http"
	"os"
	pathpkg "path"
	"slices"
	"strings"
)

// consoleHostsEnv lists extra host names (comma separated, no port) the console may be served on.
// Loopback names are always allowed.
const consoleHostsEnv = "UKAR_CONSOLE_ALLOWED_HOSTS"

// ConsoleGuardConfig configures NewConsoleGuard. Design and rules: vault 11-Domain-Reference/Loopback-API-Guard.md.
type ConsoleGuardConfig struct {
	// Addr is the listen address, for example "127.0.0.1:6583"; its port is part of every allowed host and origin.
	Addr string
	// ExtraHosts are additional host names (no port) the console is served on.
	ExtraHosts []string
	// ProtectedPrefixes are the path prefixes guarded when ProtectAll is not set; other paths pass untouched.
	ProtectedPrefixes []string
	// ProtectAll guards every path except the exemptions below, so a route added later is protected by default.
	ProtectAll bool
	// OpenPaths are exact paths a ProtectAll guard never checks (the liveness probe).
	OpenPaths []string
	// PageExact and PagePrefixes are the static console pages (GET/HEAD): host check kept, click-through allowed.
	PageExact    []string
	PagePrefixes []string
}

// ConsoleGuardConfigFromEnv builds a config for addr and prefixes, reading the extra hosts from the environment.
func ConsoleGuardConfigFromEnv(addr string, prefixes []string) ConsoleGuardConfig {
	cfg := ConsoleGuardConfig{Addr: addr, ProtectedPrefixes: prefixes}
	for _, h := range strings.Split(os.Getenv(consoleHostsEnv), ",") {
		if h = strings.TrimSpace(h); h != "" {
			cfg.ExtraHosts = append(cfg.ExtraHosts, h)
		}
	}
	return cfg
}

// NewConsoleGuard refuses requests to the guarded paths unless they come from the user's own console, MCP server,
// hook or CLI (host, origin and cross-site checks). Rationale and order of checks: vault 11-Domain-Reference/Loopback-API-Guard.md.
func NewConsoleGuard(next http.Handler, cfg ConsoleGuardConfig) http.Handler {
	hosts, origins := consoleAllowList(cfg)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isNonTCPPeer(r) {
			next.ServeHTTP(w, r)
			return
		}
		var reason string
		switch cfg.treatment(r) {
		case guardSkip:
		case guardPage:
			reason = pageRefusal(r, hosts, origins)
		default:
			reason = consoleRefusal(r, hosts, origins)
		}
		if reason != "" {
			writeError(w, http.StatusForbidden, "console_guard: "+reason)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// guardMode is how a request path is treated by the guard.
type guardMode int

const (
	guardFull guardMode = iota // host, origin and cross-site checks
	guardPage                  // static console page: host check, click-through navigation allowed
	guardSkip                  // not checked
)

// treatment decides how the guard treats r. Exemptions apply only to clean paths, so /web/../tools/x never
// borrows the exemption of the prefix it starts with.
func (c ConsoleGuardConfig) treatment(r *http.Request) guardMode {
	p := r.URL.Path
	if !c.ProtectAll {
		if hasAnyPrefix(p, c.ProtectedPrefixes) {
			return guardFull
		}
		return guardSkip
	}
	if !isCleanPath(p) {
		return guardFull
	}
	if slices.Contains(c.OpenPaths, p) {
		return guardSkip
	}
	if isReadMethod(r) && (slices.Contains(c.PageExact, p) || hasAnyPrefix(p, c.PagePrefixes)) {
		return guardPage
	}
	return guardFull
}

// isCleanPath reports whether p is in canonical form (no dot segments, no repeated slashes).
func isCleanPath(p string) bool {
	if p == "" || p[0] != '/' {
		return false
	}
	cleaned := pathpkg.Clean(p)
	return cleaned == p || cleaned+"/" == p
}

func isReadMethod(r *http.Request) bool {
	return r.Method == http.MethodGet || r.Method == http.MethodHead
}

// isNonTCPPeer reports whether the request arrived on a Unix domain socket (its address does not parse as
// host:port). A browser cannot open one and the kernel verifies the peer, so the browser checks do not apply.
func isNonTCPPeer(r *http.Request) bool {
	_, _, err := net.SplitHostPort(r.RemoteAddr)
	return err != nil
}

func consoleRefusal(r *http.Request, hosts, origins map[string]struct{}) string {
	if _, ok := hosts[strings.ToLower(r.Host)]; !ok {
		return "host_not_allowed"
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		if _, ok := origins[strings.ToLower(origin)]; !ok {
			return "origin_not_allowed"
		}
		return ""
	}
	switch strings.ToLower(r.Header.Get("Sec-Fetch-Site")) {
	case "", "same-origin", "none":
		return ""
	default:
		return "cross_site_request"
	}
}

// pageRefusal is consoleRefusal for a static console page, except that a top-level navigation from another
// site (a click on a link) is accepted. Fetches, scripts, images and frames from another site are still refused.
func pageRefusal(r *http.Request, hosts, origins map[string]struct{}) string {
	reason := consoleRefusal(r, hosts, origins)
	if reason == "cross_site_request" && isNavigation(r) {
		return ""
	}
	return reason
}

func isNavigation(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Sec-Fetch-Mode"), "navigate") &&
		strings.EqualFold(r.Header.Get("Sec-Fetch-Dest"), "document")
}

// consoleAllowList returns the allowed Host values and Origin values (lowercase).
// Loopback and listen-host names stay pinned to the listen port. ExtraHosts
// accept bare hostnames (e.g. Tailscale Serve HTTPS on 443) as well as host:port.
func consoleAllowList(cfg ConsoleGuardConfig) (hosts, origins map[string]struct{}) {
	pinned := []string{"localhost", "127.0.0.1", "[::1]"}
	port := ""
	if host, p, err := net.SplitHostPort(cfg.Addr); err == nil {
		port = p
		if host != "" && host != "0.0.0.0" && host != "::" {
			pinned = append(pinned, bracketIPv6(host))
		}
	}

	hosts = make(map[string]struct{}, len(pinned)+2*len(cfg.ExtraHosts))
	origins = make(map[string]struct{}, 2*(len(pinned)+2*len(cfg.ExtraHosts)))
	add := func(hostPort string) {
		hp := strings.ToLower(hostPort)
		hosts[hp] = struct{}{}
		origins["http://"+hp] = struct{}{}
		origins["https://"+hp] = struct{}{}
	}
	for _, name := range pinned {
		hostPort := name
		if port != "" {
			hostPort += ":" + port
		}
		add(hostPort)
	}
	for _, extra := range cfg.ExtraHosts {
		trimmed := strings.ToLower(strings.TrimSpace(extra))
		if trimmed == "" {
			continue
		}
		if _, _, err := net.SplitHostPort(trimmed); err == nil {
			add(trimmed)
			continue
		}
		// Never weaken loopback names to portless entries via ExtraHosts.
		if trimmed == "localhost" || trimmed == "127.0.0.1" || trimmed == "[::1]" || trimmed == "::1" {
			continue
		}
		host := bracketIPv6(trimmed)
		// Allow portless reverse-proxy hostname (e.g. Tailscale Serve HTTPS) and :port form.
		add(host)
		if port != "" {
			add(host + ":" + port)
		}
	}
	return hosts, origins
}

func bracketIPv6(host string) string {
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		return "[" + host + "]"
	}
	return host
}

func hasAnyPrefix(path string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}
