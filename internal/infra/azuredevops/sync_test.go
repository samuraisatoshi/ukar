package azuredevops

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// fakeDoer — in-memory Doer that captures the request and returns a canned
// response. No network access.
// ---------------------------------------------------------------------------

type fakeDoer struct {
	capturedReq *http.Request
	resp        *http.Response
	err         error
}

func (f *fakeDoer) Do(req *http.Request) (*http.Response, error) {
	f.capturedReq = req
	return f.resp, f.err
}

// ok200 returns a ready-to-use fakeDoer that yields HTTP 200 with an empty body.
func ok200() *fakeDoer {
	return &fakeDoer{resp: &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader("")),
	}}
}

// errResp returns a fakeDoer that yields the given status code and body.
func errResp(code int, body string) *fakeDoer {
	return &fakeDoer{resp: &http.Response{
		StatusCode: code,
		Body:       io.NopCloser(strings.NewReader(body)),
	}}
}

// ---------------------------------------------------------------------------
// Constructor tests
// ---------------------------------------------------------------------------

func TestNewAzureDevOpsSync_MissingOrg(t *testing.T) {
	t.Setenv(patEnvVar, "dummy-pat")
	_, err := NewAzureDevOpsSync(Config{Org: "", Project: "my-project"}, ok200())
	if err == nil {
		t.Fatal("expected error for empty Org")
	}
}

func TestNewAzureDevOpsSync_MissingProject(t *testing.T) {
	t.Setenv(patEnvVar, "dummy-pat")
	_, err := NewAzureDevOpsSync(Config{Org: "example-org", Project: ""}, ok200())
	if err == nil {
		t.Fatal("expected error for empty Project")
	}
}

func TestNewAzureDevOpsSync_MissingPAT(t *testing.T) {
	// Clear PAT to simulate missing env var.
	t.Setenv(patEnvVar, "")

	_, err := NewAzureDevOpsSync(Config{Org: "example-org", Project: "my-project"}, ok200())
	if err == nil {
		t.Fatal("expected error for missing PAT env var")
	}
	// The error message must explain the env var name but must NOT contain any
	// PAT value (trivially true here since PAT is empty — but the message must
	// not accidentally embed the env var value if it were non-empty).
	if !strings.Contains(err.Error(), patEnvVar) {
		t.Errorf("error should mention the env var name %q, got: %v", patEnvVar, err)
	}
}

func TestNewAzureDevOpsSync_PATErrorDoesNotLeakValue(t *testing.T) {
	// Even when PAT env is set to a non-empty sentinel, if construction were to
	// fail for another reason the error must not echo the PAT.
	const rawPAT = "should-not-appear-in-errors-abc123"
	t.Setenv(patEnvVar, rawPAT)

	// Force an error via empty Org (PAT is set, so constructor path proceeds
	// to the Org check first — but let's verify no leakage in any error path).
	_, err := NewAzureDevOpsSync(Config{Org: "", Project: "my-project"}, ok200())
	if err != nil && strings.Contains(err.Error(), rawPAT) {
		t.Errorf("constructor error leaks PAT value: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Push tests
// ---------------------------------------------------------------------------

func TestPush_RequestURLAndMethod(t *testing.T) {
	const rawPAT = "test-pat-url-check-789"
	t.Setenv(patEnvVar, rawPAT)

	fake := ok200()
	svc, err := NewAzureDevOpsSync(Config{Org: "example-org", Project: "my-project"}, fake)
	if err != nil {
		t.Fatalf("NewAzureDevOpsSync: %v", err)
	}

	if err := svc.Push(context.Background(), "wit/workitems", map[string]string{"k": "v"}); err != nil {
		t.Fatalf("Push: %v", err)
	}

	req := fake.capturedReq
	if req == nil {
		t.Fatal("no request captured by fakeDoer")
	}
	if req.Method != http.MethodPost {
		t.Errorf("expected POST, got %s", req.Method)
	}
	wantURLPrefix := "https://dev.azure.com/example-org/my-project/_apis/wit/workitems"
	if !strings.HasPrefix(req.URL.String(), wantURLPrefix) {
		t.Errorf("expected URL prefix %q, got %q", wantURLPrefix, req.URL.String())
	}
	if !strings.Contains(req.URL.String(), "api-version=7.0") {
		t.Errorf("expected api-version=7.0 in URL, got %q", req.URL.String())
	}
}

func TestPush_AuthorizationHeaderIsBasic(t *testing.T) {
	const rawPAT = "test-pat-auth-header-456"
	t.Setenv(patEnvVar, rawPAT)

	fake := ok200()
	svc, _ := NewAzureDevOpsSync(Config{Org: "EXAMPLE", Project: "my-project"}, fake)
	_ = svc.Push(context.Background(), "wit/workitems", nil)

	authHeader := fake.capturedReq.Header.Get("Authorization")
	if !strings.HasPrefix(authHeader, "Basic ") {
		t.Errorf("expected Basic auth header, got %q", authHeader)
	}

	// Verify the encoding is correct: base64(":"+PAT).
	wantEncoded := base64.StdEncoding.EncodeToString([]byte(":" + rawPAT))
	wantHeader := "Basic " + wantEncoded
	if authHeader != wantHeader {
		t.Errorf("Authorization header mismatch:\n got:  %q\n want: %q", authHeader, wantHeader)
	}
}

func TestPush_RawPATNotInAuthHeader(t *testing.T) {
	// The Authorization header contains base64-encoded data, not the raw PAT.
	const rawPAT = "raw-pat-must-not-appear-plaintext-321"
	t.Setenv(patEnvVar, rawPAT)

	fake := ok200()
	svc, _ := NewAzureDevOpsSync(Config{Org: "EXAMPLE", Project: "my-project"}, fake)
	_ = svc.Push(context.Background(), "wit/workitems", nil)

	authHeader := fake.capturedReq.Header.Get("Authorization")
	if strings.Contains(authHeader, rawPAT) {
		t.Errorf("raw PAT appears in plain text in Authorization header: %q", authHeader)
	}
}

func TestPush_Non2xx_ErrorWithBody(t *testing.T) {
	const rawPAT = "test-pat-non2xx-567"
	t.Setenv(patEnvVar, rawPAT)

	fake := errResp(http.StatusUnauthorized, "invalid token")
	svc, _ := NewAzureDevOpsSync(Config{Org: "EXAMPLE", Project: "my-project"}, fake)

	err := svc.Push(context.Background(), "wit/workitems", nil)
	if err == nil {
		t.Fatal("expected error for 401 response, got nil")
	}
	if !strings.Contains(err.Error(), "401") {
		t.Errorf("expected HTTP status in error, got: %v", err)
	}
	if !strings.Contains(err.Error(), "invalid token") {
		t.Errorf("expected body snippet in error, got: %v", err)
	}
	// Auth header must never be echoed.
	if strings.Contains(err.Error(), "Authorization") {
		t.Errorf("error must not echo the Authorization header, got: %v", err)
	}
}

func TestPush_RawPATNotInNon2xxError(t *testing.T) {
	// CRITICAL: even if ADO echoes the PAT back in the error body,
	// our maskPAT call must prevent it from leaking in the returned error.
	const rawPAT = "super-secret-test-pat-must-not-leak-abc"
	t.Setenv(patEnvVar, rawPAT)

	// Simulate ADO reflecting the PAT in the error response body.
	fake := errResp(http.StatusForbidden, "access denied for token: "+rawPAT)
	svc, _ := NewAzureDevOpsSync(Config{Org: "EXAMPLE", Project: "my-project"}, fake)

	err := svc.Push(context.Background(), "wit/workitems", nil)
	if err == nil {
		t.Fatal("expected error for 403 response, got nil")
	}
	// The raw PAT must NOT appear anywhere in the error string.
	if strings.Contains(err.Error(), rawPAT) {
		t.Errorf("raw PAT leaked in error message: %v", err)
	}
	// But some masked indicator should be present (*** from maskPAT).
	if !strings.Contains(err.Error(), "***") {
		t.Errorf("expected *** mask in error where PAT was present, got: %v", err)
	}
}

func TestPush_Non2xx_NoAuthHeaderInError(t *testing.T) {
	const rawPAT = "no-header-echo-pat-999"
	t.Setenv(patEnvVar, rawPAT)

	fake := errResp(http.StatusBadRequest, "bad request")
	svc, _ := NewAzureDevOpsSync(Config{Org: "EXAMPLE", Project: "my-project"}, fake)

	err := svc.Push(context.Background(), "wit/workitems", nil)
	// Authorization header value must not appear in the error.
	wantEncoded := "Basic " + base64.StdEncoding.EncodeToString([]byte(":"+rawPAT))
	if strings.Contains(err.Error(), wantEncoded) {
		t.Errorf("encoded Authorization header leaked in error: %v", err)
	}
}

func TestPush_ContentTypeHeader(t *testing.T) {
	const rawPAT = "ct-header-test-pat"
	t.Setenv(patEnvVar, rawPAT)

	fake := ok200()
	svc, _ := NewAzureDevOpsSync(Config{Org: "EXAMPLE", Project: "my-project"}, fake)
	_ = svc.Push(context.Background(), "wit/workitems", map[string]int{"x": 1})

	ct := fake.capturedReq.Header.Get("Content-Type")
	if ct != "application/json" {
		t.Errorf("expected Content-Type: application/json, got %q", ct)
	}
}
