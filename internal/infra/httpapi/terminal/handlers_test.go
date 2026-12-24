package terminalhttp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// ---------------------------------------------------------------- fakes

type fakePort struct {
	mu         sync.Mutex
	started    []domainpty.TerminalStartRequest
	startErr   error
	listed     []domainpty.TerminalSession
	inputs     [][]byte
	inputErr   error
	resized    [][2]uint16
	resizeErr  error
	closed     []string
	closeErr   error
	attachFrom int64
	attachErr  error
	stream     *domainpty.TerminalStream
	profiles   []domainpty.TerminalProfile
}

var _ domainpty.TerminalPort = (*fakePort)(nil)

func (f *fakePort) StartTerminal(_ context.Context, req domainpty.TerminalStartRequest) (domainpty.TerminalSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, req)
	if f.startErr != nil {
		return domainpty.TerminalSession{}, f.startErr
	}
	return domainpty.TerminalSession{ID: "sess-1", WorkspaceID: req.WorkspaceID, Profile: req.Profile, Rows: req.Rows, Cols: req.Cols,
		CreatedAt: time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC), LastActivity: time.Date(2026, 11, 7, 12, 0, 1, 0, time.UTC), Running: true}, nil
}

func (f *fakePort) ListTerminals(context.Context, string) ([]domainpty.TerminalSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.listed, nil
}

func (f *fakePort) TerminalInput(_ context.Context, _ string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.inputErr != nil {
		return f.inputErr
	}
	f.inputs = append(f.inputs, append([]byte(nil), data...))
	return nil
}

func (f *fakePort) ResizeTerminal(_ context.Context, _ string, rows, cols uint16) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.resizeErr != nil {
		return f.resizeErr
	}
	f.resized = append(f.resized, [2]uint16{rows, cols})
	return nil
}

func (f *fakePort) AttachTerminal(_ context.Context, _ string, from int64) (*domainpty.TerminalStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.attachFrom = from
	if f.attachErr != nil {
		return nil, f.attachErr
	}
	return f.stream, nil
}

func (f *fakePort) CloseTerminal(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closeErr != nil {
		return f.closeErr
	}
	f.closed = append(f.closed, id)
	return nil
}

func (f *fakePort) TerminalProfiles() []domainpty.TerminalProfile { return f.profiles }

func (f *fakePort) startedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.started)
}

func dirUnderWork(_ context.Context, id string) (string, error) { return "/work/" + id, nil }

func newHandlers(port *fakePort, token string) *Handlers {
	port.profiles = []domainpty.TerminalProfile{"claude", "opencode"}
	return NewHandlers(port, dirUnderWork, token)
}

func serve(h *Handlers) *http.ServeMux {
	mux := http.NewServeMux()
	h.Register(mux)
	return mux
}

func doPost(mux http.Handler, path, body string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func errorOf(t *testing.T, rec *httptest.ResponseRecorder) (msg, code string) {
	t.Helper()
	var body struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body is not JSON: %q (%v)", rec.Body.String(), err)
	}
	return body.Error, body.Code
}

// ---------------------------------------------------------------- start

func TestStart_ResolvesTheWorkspaceDirectoryAndStartsTheProfile(t *testing.T) {
	port := &fakePort{}
	rec := doPost(serve(newHandlers(port, "")), "/tools/terminal.session-start", `{"workspace_id":"WS","profile":"claude","rows":30,"cols":100}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	want := domainpty.TerminalStartRequest{WorkspaceID: "WS", Profile: "claude", Dir: "/work/WS", Rows: 30, Cols: 100}
	if len(port.started) != 1 || port.started[0] != want {
		t.Fatalf("started %+v, want %+v", port.started, want)
	}
	var got struct {
		ID, WorkspaceID, Profile string
		Rows, Cols               int
		Running                  bool
		CreatedAt                string `json:"created_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != "sess-1" || got.Profile != "claude" || got.Rows != 30 || got.Cols != 100 || !got.Running || got.CreatedAt != "2026-11-07T12:00:00Z" {
		t.Fatalf("response = %+v (%s)", got, rec.Body.String())
	}
}

// The directory and the program are decided by the core, never by the browser.
func TestStart_NeverTakesTheDirectoryOrTheCommandFromTheRequest(t *testing.T) {
	port := &fakePort{}
	body := `{"workspace_id":"WS","profile":"claude","dir":"/etc","cwd":"/etc","command":"rm -rf /","argv":["sh"],"env":{"X":"1"}}`
	if rec := doPost(serve(newHandlers(port, "")), "/tools/terminal.session-start", body, nil); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if len(port.started) != 1 || port.started[0].Dir != "/work/WS" || port.started[0].Profile != "claude" {
		t.Fatalf("started %+v: the request must not choose the directory or the program", port.started)
	}
}

func TestStart_ErrorsAreMappedToStatusesTheConsoleCanShow(t *testing.T) {
	notFound := fmt.Errorf("%w: WS", workspace.ErrNotFound)
	for _, c := range []struct {
		name     string
		body     string
		resolver DirResolver
		startErr error
		want     int
		wantMsg  string
	}{
		{"no workspace", `{"profile":"claude"}`, nil, nil, 400, "workspace_id"},
		{"no profile", `{"workspace_id":"WS"}`, nil, nil, 400, "profile"},
		{"bad json", `{`, nil, nil, 400, "invalid JSON"},
		{"unknown workspace", `{"workspace_id":"WS","profile":"claude"}`, func(context.Context, string) (string, error) { return "", notFound }, nil, 404, "workspace not found"},
		{"unknown profile", `{"workspace_id":"WS","profile":"x"}`, nil, fmt.Errorf("%w: x", domainpty.ErrTerminalProfileUnknown), 400, "unknown terminal profile"},
		{"too many", `{"workspace_id":"WS","profile":"claude"}`, nil, domainpty.ErrTerminalLimit, 429, "too many"},
		{"directory missing on this machine", `{"workspace_id":"WS","profile":"claude"}`, nil, domainpty.ErrTerminalDir, 422, "directory"},
	} {
		port := &fakePort{startErr: c.startErr}
		h := newHandlers(port, "")
		if c.resolver != nil {
			h.dir = c.resolver
		}
		rec := doPost(serve(h), "/tools/terminal.session-start", c.body, nil)
		if rec.Code != c.want {
			t.Errorf("%s: status %d, want %d (%s)", c.name, rec.Code, c.want, rec.Body.String())
			continue
		}
		if msg, _ := errorOf(t, rec); !strings.Contains(msg, c.wantMsg) {
			t.Errorf("%s: error %q does not mention %q", c.name, msg, c.wantMsg)
		}
	}
}

func TestStart_UnsupportedPlatformIsExplainedAndNeverReachesTheManager(t *testing.T) {
	port := &fakePort{}
	h := newHandlers(port, "").WithPlatformSupported(false)
	mux := serve(h)

	rec := doPost(mux, "/tools/terminal.session-start", `{"workspace_id":"WS","profile":"claude"}`, nil)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status %d, want 501", rec.Code)
	}
	msg, code := errorOf(t, rec)
	if code != "terminal_unsupported_platform" || !strings.Contains(msg, "Windows") {
		t.Fatalf("error = %q code = %q; the dock needs a readable message and a stable code", msg, code)
	}
	if port.startedCount() != 0 {
		t.Fatal("the manager was asked to start a terminal on an unsupported platform")
	}

	caps := doPost(mux, "/tools/terminal.capabilities", `{}`, nil)
	if !strings.Contains(caps.Body.String(), `"supported":false`) {
		t.Fatalf("capabilities = %s, want supported false", caps.Body.String())
	}
}

func TestCapabilities_ListsTheProfilesTheCoreCanLaunch(t *testing.T) {
	rec := doPost(serve(newHandlers(&fakePort{}, "")), "/tools/terminal.capabilities", `{}`, nil)
	var got struct {
		Supported     bool     `json:"supported"`
		Profiles      []string `json:"profiles"`
		MaxInputBytes int      `json:"max_input_bytes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Supported || strings.Join(got.Profiles, ",") != "claude,opencode" || got.MaxInputBytes != maxInputBytes {
		t.Fatalf("capabilities = %+v", got)
	}
}

// ---------------------------------------------------------------- auth and request shape

func TestToken_WhenConfiguredIsRequiredEvenFromTheLoopback(t *testing.T) {
	port := &fakePort{}
	mux := serve(newHandlers(port, "s3cret-token"))
	body := `{"workspace_id":"WS","profile":"claude"}`

	for name, hdr := range map[string]map[string]string{
		"no header":      nil,
		"wrong token":    {"Authorization": "Bearer nope"},
		"wrong scheme":   {"Authorization": "Basic s3cret-token"},
		"empty bearer":   {"Authorization": "Bearer "},
		"token in query": nil,
	} {
		path := "/tools/terminal.session-start"
		if name == "token in query" {
			path += "?token=s3cret-token" // tokens in URLs leak into logs: never accepted
		}
		if rec := doPost(mux, path, body, hdr); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401", name, rec.Code)
		}
	}
	if port.startedCount() != 0 {
		t.Fatal("an unauthenticated request reached the manager")
	}
	if rec := doPost(mux, "/tools/terminal.session-start", body, map[string]string{"Authorization": "Bearer s3cret-token"}); rec.Code != http.StatusOK {
		t.Fatalf("correct token: status %d: %s", rec.Code, rec.Body.String())
	}
}

// A cross-site form can send text/plain without a preflight; refusing anything but JSON closes that door even if
// the same-console guard were ever bypassed.
func TestPosts_MustBeJSON(t *testing.T) {
	port := &fakePort{}
	mux := serve(newHandlers(port, ""))
	for _, ct := range []string{"text/plain", "application/x-www-form-urlencoded", "multipart/form-data; boundary=x", ""} {
		req := httptest.NewRequest(http.MethodPost, "/tools/terminal.session-start", strings.NewReader(`{"workspace_id":"WS","profile":"claude"}`))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Errorf("content type %q: status %d, want 415", ct, rec.Code)
		}
	}
	if port.startedCount() != 0 {
		t.Fatal("a non-JSON request reached the manager")
	}
	if rec := doPost(mux, "/tools/terminal.session-start", `{"workspace_id":"WS","profile":"claude"}`, map[string]string{"Content-Type": "application/json; charset=utf-8"}); rec.Code != http.StatusOK {
		t.Fatalf("application/json with a charset must work, got %d", rec.Code)
	}
}

// ---------------------------------------------------------------- input, resize, close, list

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestInput_DecodesBase64AndWritesTheBytes(t *testing.T) {
	port := &fakePort{}
	mux := serve(newHandlers(port, ""))
	// keystrokes and pasted text are arbitrary bytes, including control and non-UTF-8 ones
	raw := "ls -la\r\x1b[A\x03\xff\xfe"
	if rec := doPost(mux, "/tools/terminal.session-input", fmt.Sprintf(`{"id":"sess-1","data":%q}`, b64(raw)), nil); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if len(port.inputs) != 1 || string(port.inputs[0]) != raw {
		t.Fatalf("input bytes = %q, want %q", port.inputs, raw)
	}
}

func TestInput_RejectsWhatItCannotDeliver(t *testing.T) {
	big := strings.Repeat("x", maxInputBytes+1)
	for _, c := range []struct {
		name     string
		body     string
		inputErr error
		want     int
	}{
		{"no id", fmt.Sprintf(`{"data":%q}`, b64("x")), nil, 400},
		{"no data", `{"id":"sess-1"}`, nil, 400},
		{"not base64", `{"id":"sess-1","data":"%%%not-base64"}`, nil, 400},
		{"too large", fmt.Sprintf(`{"id":"sess-1","data":%q}`, b64(big)), nil, 413},
		{"unknown session", fmt.Sprintf(`{"id":"nope","data":%q}`, b64("x")), domainpty.ErrSessionNotFound, 404},
		{"program already exited", fmt.Sprintf(`{"id":"sess-1","data":%q}`, b64("x")), errors.New("pty: terminal input: write: input/output error"), 409},
	} {
		port := &fakePort{inputErr: c.inputErr}
		rec := doPost(serve(newHandlers(port, "")), "/tools/terminal.session-input", c.body, nil)
		if rec.Code != c.want {
			t.Errorf("%s: status %d, want %d (%s)", c.name, rec.Code, c.want, rec.Body.String())
		}
	}
}

func TestResize_PassesTheSizeAndRejectsNonsense(t *testing.T) {
	port := &fakePort{}
	mux := serve(newHandlers(port, ""))
	if rec := doPost(mux, "/tools/terminal.session-resize", `{"id":"sess-1","rows":40,"cols":120}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if len(port.resized) != 1 || port.resized[0] != [2]uint16{40, 120} {
		t.Fatalf("resized %v, want [[40 120]]", port.resized)
	}
	for name, body := range map[string]string{
		"zero rows": `{"id":"sess-1","rows":0,"cols":80}`,
		"zero cols": `{"id":"sess-1","rows":24,"cols":0}`,
		"negative":  `{"id":"sess-1","rows":-1,"cols":80}`,
		"too big":   `{"id":"sess-1","rows":70000,"cols":80}`,
		"no id":     `{"rows":24,"cols":80}`,
	} {
		if rec := doPost(mux, "/tools/terminal.session-resize", body, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, rec.Code)
		}
	}
	missing := serve(newHandlers(&fakePort{resizeErr: domainpty.ErrSessionNotFound}, ""))
	if rec := doPost(missing, "/tools/terminal.session-resize", `{"id":"nope","rows":24,"cols":80}`, nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown session: status %d, want 404", rec.Code)
	}
}

func TestClose_EndsTheSession(t *testing.T) {
	port := &fakePort{}
	mux := serve(newHandlers(port, ""))
	if rec := doPost(mux, "/tools/terminal.session-close", `{"id":"sess-1"}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if len(port.closed) != 1 || port.closed[0] != "sess-1" {
		t.Fatalf("closed %v", port.closed)
	}
	if rec := doPost(mux, "/tools/terminal.session-close", `{}`, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("no id: status %d, want 400", rec.Code)
	}
	gone := serve(newHandlers(&fakePort{closeErr: domainpty.ErrSessionNotFound}, ""))
	if rec := doPost(gone, "/tools/terminal.session-close", `{"id":"nope"}`, nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown session: status %d, want 404", rec.Code)
	}
}

func TestList_ReturnsTheWorkspacesTerminals(t *testing.T) {
	port := &fakePort{listed: []domainpty.TerminalSession{{ID: "a", WorkspaceID: "WS", Profile: "claude", Rows: 24, Cols: 80, Running: true}}}
	rec := doPost(serve(newHandlers(port, "")), "/tools/terminal.session-list", `{"workspace_id":"WS"}`, nil)
	var got struct {
		Sessions []struct {
			ID      string `json:"id"`
			Profile string `json:"profile"`
			Running bool   `json:"running"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Sessions) != 1 || got.Sessions[0].ID != "a" || got.Sessions[0].Profile != "claude" || !got.Sessions[0].Running {
		t.Fatalf("list = %s (%v)", rec.Body.String(), err)
	}

	empty := doPost(serve(newHandlers(&fakePort{}, "")), "/tools/terminal.session-list", `{}`, nil)
	if !strings.Contains(empty.Body.String(), `"sessions":[]`) {
		t.Fatalf("an empty list must be [] and not null: %s", empty.Body.String())
	}
}

// What the user types and sees can include passwords and tokens: the handlers log nothing about it.
func TestNothingTypedIsEverLogged(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)

	port := &fakePort{inputErr: errors.New("write failed")}
	mux := serve(newHandlers(port, ""))
	secret := "correct-horse-battery-staple"
	doPost(mux, "/tools/terminal.session-input", fmt.Sprintf(`{"id":"sess-1","data":%q}`, b64(secret)), nil)
	port.inputErr = nil
	doPost(mux, "/tools/terminal.session-input", fmt.Sprintf(`{"id":"sess-1","data":%q}`, b64(secret)), nil)

	out := logs.String()
	if strings.Contains(out, secret) || strings.Contains(out, b64(secret)) {
		t.Fatalf("typed input reached the logs: %s", out)
	}
}
