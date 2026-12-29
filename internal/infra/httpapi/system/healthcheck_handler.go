package syshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/extplugin"
	"github.com/samuraisatoshi/ukar/internal/domain/lsp"
	"github.com/samuraisatoshi/ukar/internal/domain/portability"
	"github.com/samuraisatoshi/ukar/internal/infra/magnitude"
	"github.com/samuraisatoshi/ukar/internal/infra/tipiti"
)

const healthcheckTimeout = 5 * time.Second

// HealthStatus is the result of a single system probe.
type HealthStatus struct {
	Status    string `json:"status"` // "ok" | "warn" | "error"
	Detail    string `json:"detail,omitempty"`
	LatencyMs int64  `json:"latency_ms,omitempty"`
}

// LSPServerStatus reports availability of a single LSP server binary.
type LSPServerStatus struct {
	Language string `json:"language"`
	Binary   string `json:"binary"`
	Status   string `json:"status"`         // "ok" | "missing"
	Path     string `json:"path,omitempty"` // resolved absolute path when status == "ok"
}

// HealthcheckResponse is the full system health payload.
type HealthcheckResponse struct {
	Status     string                            `json:"status"` // "healthy" | "degraded" | "unhealthy"
	Components map[string]HealthStatus           `json:"components"`
	Plugins    map[string]extplugin.PluginStatus `json:"plugins,omitempty"`
	LSPServers []LSPServerStatus                 `json:"lsp_servers"`
	CheckedAt  string                            `json:"checked_at"`
}

// HealthcheckHandlers exposes GET /tools/healthcheck.
type HealthcheckHandlers struct {
	ollamaURL          string
	version            string
	execPathFn         func() (string, error)
	pluginProber       extplugin.ProbePort
	tipitiProber       func(context.Context) portability.ProbeResult
	aiProviderProber   func(context.Context) HealthStatus
	activeProviderName func() string
	pgProber           func(context.Context) HealthStatus
}

// WithPGProber injects a rich database probe (mode, TLS, pooler, latency, extensions).
func (h *HealthcheckHandlers) WithPGProber(fn func(context.Context) HealthStatus) *HealthcheckHandlers {
	h.pgProber = fn
	return h
}

// WithAIProviderProber injects a config-driven active AI provider health probe.
func (h *HealthcheckHandlers) WithAIProviderProber(fn func(context.Context) HealthStatus) *HealthcheckHandlers {
	h.aiProviderProber = fn
	return h
}

// WithActiveProviderName injects the resolver returning the effective AI provider name.
func (h *HealthcheckHandlers) WithActiveProviderName(fn func() string) *HealthcheckHandlers {
	h.activeProviderName = fn
	return h
}

// WithTipitiProber overrides the default Tipiti CLI readiness probe.
func (h *HealthcheckHandlers) WithTipitiProber(p func(context.Context) portability.ProbeResult) *HealthcheckHandlers {
	h.tipitiProber = p
	return h
}

// WithVersion sets the running daemon build version reported by the daemon probe.
func (h *HealthcheckHandlers) WithVersion(v string) *HealthcheckHandlers {
	h.version = strings.TrimSpace(v)
	return h
}

// WithPluginProber attaches an optional cached external plugin prober.
func (h *HealthcheckHandlers) WithPluginProber(p extplugin.ProbePort) *HealthcheckHandlers {
	h.pluginProber = p
	return h
}

// NewHealthcheckHandlers creates the handler; pass empty ollamaURL to use the default.
func NewHealthcheckHandlers(ollamaURL string) *HealthcheckHandlers {
	if ollamaURL == "" {
		ollamaURL = "http://localhost:11434"
	}
	return &HealthcheckHandlers{ollamaURL: ollamaURL, execPathFn: os.Executable}
}

func (h *HealthcheckHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /tools/healthcheck", h.handle)
}

func (h *HealthcheckHandlers) handle(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), healthcheckTimeout)
	defer cancel()

	type namedProbe struct {
		name string
		fn   func(context.Context) HealthStatus
	}

	activeProv := ""
	if h.activeProviderName != nil {
		activeProv = strings.TrimSpace(h.activeProviderName())
	}
	ollamaProbe := h.probeOllama
	if activeProv != "" && !strings.EqualFold(activeProv, "ollama") && strings.TrimSpace(os.Getenv("OLLAMA_URL")) == "" {
		ollamaProbe = func(_ context.Context) HealthStatus {
			return HealthStatus{Status: "ok", Detail: fmt.Sprintf("skipped (active provider: %s)", activeProv)}
		}
	}

	pgProbe := h.probePG
	if h.pgProber != nil {
		pgProbe = h.pgProber
	}
	probes := []namedProbe{
		{"daemon", h.probeDaemon},
		{"pg", pgProbe},
		{"ollama", ollamaProbe},
		{"mcp", h.probeMCP},
		{"broker", h.probeBroker},
		{"lsp_servers", h.probeLSPServers},
		{"tipiti", h.probeTipiti},
	}
	if h.aiProviderProber != nil {
		probes = append(probes, namedProbe{"ai_provider", h.aiProviderProber})
	}
	if strings.TrimSpace(os.Getenv("MAGNITUDE_URL")) != "" || strings.EqualFold(strings.TrimSpace(os.Getenv("UKAR_AI_PROVIDER")), "magnitude") {
		probes = append(probes, namedProbe{"magnitude", h.probeMagnitude})
	}

	type result struct {
		idx    int
		status HealthStatus
	}
	ch := make(chan result, len(probes))

	var wg sync.WaitGroup
	for i, p := range probes {
		wg.Add(1)
		go func(idx int, fn func(context.Context) HealthStatus) {
			defer wg.Done()
			ch <- result{idx: idx, status: fn(ctx)}
		}(i, p.fn)
	}
	wg.Wait()
	close(ch)

	statuses := make([]HealthStatus, len(probes))
	for r := range ch {
		statuses[r.idx] = r.status
	}

	components := make(map[string]HealthStatus, len(probes))
	hasError, hasWarn := false, false
	for i, p := range probes {
		components[p.name] = statuses[i]
		switch statuses[i].Status {
		case "error":
			hasError = true
		case "warn":
			hasWarn = true
		}
	}

	overall := "healthy"
	if hasError {
		overall = "unhealthy"
	} else if hasWarn {
		overall = "degraded"
	}

	lspStatuses := h.buildLSPStatuses()
	var plugins map[string]extplugin.PluginStatus
	if h.pluginProber != nil {
		plugins = h.pluginProber.ProbeAll(ctx)
	}

	httputil.WriteJSON(w, http.StatusOK, HealthcheckResponse{
		Status:     overall,
		Components: components,
		Plugins:    plugins,
		LSPServers: lspStatuses,
		CheckedAt:  time.Now().UTC().Format(time.RFC3339),
	})
}

// ── probes ────────────────────────────────────────────────────────────────────

func (h *HealthcheckHandlers) probeDaemon(_ context.Context) HealthStatus {
	fn := h.execPathFn
	if fn == nil {
		fn = os.Executable
	}
	exe, err := fn()
	resolved := exe
	verDisplay := h.version
	if verDisplay == "" {
		verDisplay = "unset"
	}
	if err != nil {
		detail := fmt.Sprintf("pid=%d version=%s bin=unknown (%v)", os.Getpid(), verDisplay, err)
		return HealthStatus{Status: "warn", Detail: detail}
	}
	if r, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		resolved = r
	}
	detail := fmt.Sprintf("pid=%d version=%s bin=%s", os.Getpid(), verDisplay, resolved)
	if h.version == "dev" {
		return HealthStatus{Status: "warn", Detail: detail + " (dev build)"}
	}
	if strings.HasSuffix(filepath.ToSlash(resolved), "/dist/ukar-core") {
		return HealthStatus{Status: "warn", Detail: detail + " (running from /dist/)"}
	}
	if expected := strings.TrimSpace(os.Getenv("UKAR_EXPECTED_BIN")); expected != "" {
		expResolved := expected
		if r, rerr := filepath.EvalSymlinks(expected); rerr == nil {
			expResolved = r
		}
		if resolved != expResolved {
			return HealthStatus{Status: "warn", Detail: detail + " (expected " + expResolved + ")"}
		}
	}
	return HealthStatus{Status: "ok", Detail: detail}
}

func (h *HealthcheckHandlers) probePG(ctx context.Context) HealthStatus {
	dsn := os.Getenv("UKAR_PG_DSN")
	if dsn == "" {
		return HealthStatus{Status: "warn", Detail: "UKAR_PG_DSN not set"}
	}
	host := extractPGHost(dsn)
	start := time.Now()
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", host)
	if err != nil {
		return HealthStatus{Status: "error", Detail: fmt.Sprintf("pg unreachable: %v", err)}
	}
	conn.Close()
	return HealthStatus{Status: "ok", LatencyMs: time.Since(start).Milliseconds()}
}

func (h *HealthcheckHandlers) probeOllama(ctx context.Context) HealthStatus {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.ollamaURL+"/api/tags", nil)
	if err != nil {
		return HealthStatus{Status: "error", Detail: err.Error()}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return HealthStatus{Status: "warn", Detail: fmt.Sprintf("ollama unreachable: %v", err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return HealthStatus{Status: "warn", Detail: fmt.Sprintf("ollama returned HTTP %d", resp.StatusCode)}
	}
	return HealthStatus{Status: "ok", LatencyMs: time.Since(start).Milliseconds()}
}

func (h *HealthcheckHandlers) probeMagnitude(ctx context.Context) HealthStatus {
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("MAGNITUDE_URL")), "/")
	if baseURL == "" {
		baseURL = magnitude.DefaultBaseURL
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	start := time.Now()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, baseURL+"/models", nil)
	if err != nil {
		return HealthStatus{Status: "error", Detail: err.Error()}
	}
	if key := strings.TrimSpace(os.Getenv("MAGNITUDE_API_KEY")); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return HealthStatus{Status: "warn", Detail: fmt.Sprintf("magnitude unreachable: %v", err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return HealthStatus{Status: "warn", Detail: fmt.Sprintf("magnitude returned HTTP %d", resp.StatusCode)}
	}
	var payload struct {
		Data []json.RawMessage `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&payload)
	return HealthStatus{
		Status:    "ok",
		Detail:    fmt.Sprintf("models=%d", len(payload.Data)),
		LatencyMs: time.Since(start).Milliseconds(),
	}
}

func (h *HealthcheckHandlers) probeMCP(_ context.Context) HealthStatus {
	configPath := os.Getenv("UKAR_CONFIG_PATH")
	if configPath == "" {
		configPath = os.Getenv("HOME") + "/.ukar"
	}
	info, err := os.Stat(configPath)
	if err != nil {
		return HealthStatus{Status: "warn", Detail: fmt.Sprintf("config path not found: %s", configPath)}
	}
	if !info.IsDir() {
		return HealthStatus{Status: "warn", Detail: fmt.Sprintf("config path is not a directory: %s", configPath)}
	}
	return HealthStatus{Status: "ok", Detail: configPath}
}

func (h *HealthcheckHandlers) probeBroker(ctx context.Context) HealthStatus {
	// The broker runs IN-CORE inside ukar-core (same process), not as a separate
	// TCP service — so its liveness is the ukar-core HTTP listener. Probe UKAR_ADDR
	// (default loopback :6583), not the legacy phantom :7375 which never listened
	// and pinned healthcheck to a permanent false-negative "degraded" (CD-759).
	addr := os.Getenv("UKAR_ADDR")
	if addr == "" {
		addr = "127.0.0.1:6583"
	}
	// Normalise non-dialable bind hosts (":port" / "0.0.0.0:port") to loopback.
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	} else if strings.HasPrefix(addr, "0.0.0.0:") {
		addr = "127.0.0.1:" + strings.TrimPrefix(addr, "0.0.0.0:")
	}
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return HealthStatus{Status: "warn", Detail: fmt.Sprintf("in-core broker unreachable at %s: %v", addr, err)}
	}
	conn.Close()
	return HealthStatus{Status: "ok", Detail: "in-core @ " + addr}
}

// probeLSPServers reports degraded when one or more LSP server binaries are missing.
func (h *HealthcheckHandlers) probeLSPServers(ctx context.Context) HealthStatus {
	_ = ctx
	probes := lsp.DefaultRegistry.ProbeAll()
	missing := 0
	for _, p := range probes {
		if p.Status == lsp.ProbeStatusMissing {
			missing++
		}
	}
	if missing == 0 {
		return HealthStatus{Status: "ok", Detail: fmt.Sprintf("%d LSP servers available", len(probes))}
	}
	return HealthStatus{
		Status: "warn",
		Detail: fmt.Sprintf("%d/%d LSP servers missing — run 'make lsp-servers'", missing, len(probes)),
	}
}

// buildLSPStatuses returns one LSPServerStatus per registered language.
func (h *HealthcheckHandlers) buildLSPStatuses() []LSPServerStatus {
	probes := lsp.DefaultRegistry.ProbeAll()
	out := make([]LSPServerStatus, 0, len(probes))
	for _, p := range probes {
		out = append(out, LSPServerStatus{
			Language: p.Language,
			Binary:   p.Binary,
			Status:   string(p.Status),
			Path:     p.Path,
		})
	}
	return out
}

// extractPGHost parses a postgres DSN and returns "host:port" for TCP probing.
func (h *HealthcheckHandlers) probeTipiti(ctx context.Context) HealthStatus {
	fn := h.tipitiProber
	if fn == nil {
		fn = tipiti.NewCLIAdapter().Probe
	}
	res := fn(ctx)
	if !res.Available {
		return HealthStatus{Status: "warn", Detail: "tipiti binary not found — " + res.InstallHint}
	}
	if !res.NFSv3Ready {
		return HealthStatus{Status: "warn", Detail: fmt.Sprintf("%s present, OS NFSv3 mount tool missing", res.Version)}
	}
	return HealthStatus{Status: "ok", Detail: fmt.Sprintf("%s (nfsv3=%s)", res.Version, res.MountTool)}
}

func extractPGHost(dsn string) string {
	if idx := strings.Index(dsn, "@"); idx != -1 {
		rest := dsn[idx+1:]
		if slash := strings.Index(rest, "/"); slash != -1 {
			rest = rest[:slash]
		}
		if !strings.Contains(rest, ":") {
			rest += ":5432"
		}
		return rest
	}
	return "localhost:5432"
}
