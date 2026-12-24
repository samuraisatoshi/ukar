// Package azuredevops provides an HTTP client for the Azure DevOps REST API.
// Auth reads PAT from the OS Keychain via CredentialStore — never from env vars.
package azuredevops

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/azurecred"
)

const (
	adoAPIv71 = "7.1"
	bodyLimit = 512 // bytes snipped in error messages
)

// ADOClient is a generic Azure DevOps REST API client that reads its PAT from
// the OS Keychain on every request. The PAT is never stored in a field.
type ADOClient struct {
	org    string
	store  domain.CredentialStore
	client *http.Client
}

// NewADOClient constructs an ADOClient. org is the Azure DevOps organisation
// name (e.g. "example-org").
func NewADOClient(org string, store domain.CredentialStore) *ADOClient {
	return &ADOClient{
		org:    org,
		store:  store,
		client: &http.Client{Timeout: 30 * time.Second},
	}
}

// Get performs GET https://dev.azure.com/{org}/{project}/_apis/{path}.
func (c *ADOClient) Get(ctx context.Context, project, path string, params map[string]string) (json.RawMessage, error) {
	return c.do(ctx, http.MethodGet, project, path, params, "application/json", nil)
}

// Post performs POST with a JSON body.
func (c *ADOClient) Post(ctx context.Context, project, path string, body any) (json.RawMessage, error) {
	return c.do(ctx, http.MethodPost, project, path, nil, "application/json", body)
}

// Patch performs PATCH with a JSON-Patch body (Content-Type: application/json-patch+json).
func (c *ADOClient) Patch(ctx context.Context, project, path string, body any) (json.RawMessage, error) {
	return c.do(ctx, http.MethodPatch, project, path, nil, "application/json-patch+json", body)
}

// PatchJSON performs PATCH with a plain JSON body (not JSON Patch).
func (c *ADOClient) PatchJSON(ctx context.Context, project, path string, body any) (json.RawMessage, error) {
	return c.do(ctx, http.MethodPatch, project, path, nil, "application/json", body)
}

// Delete performs DELETE (no body; ignores response body on success).
func (c *ADOClient) Delete(ctx context.Context, project, path string) error {
	_, err := c.do(ctx, http.MethodDelete, project, path, nil, "application/json", nil)
	return err
}

// ── internals ─────────────────────────────────────────────────────────────────

func (c *ADOClient) authHeader() (string, error) {
	pat, err := c.store.Get(domain.Account(domain.CredentialTypePAT, c.org))
	if err != nil {
		return "", fmt.Errorf("ado auth: PAT not configured for org %q — use Settings → Credentials: %w", c.org, err)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(":" + pat))
	return "Basic " + encoded, nil
}

func (c *ADOClient) buildURL(project, path string, params map[string]string) string {
	var sb strings.Builder
	sb.WriteString("https://dev.azure.com/")
	sb.WriteString(url.PathEscape(c.org))
	if project != "" {
		sb.WriteByte('/')
		sb.WriteString(url.PathEscape(project))
	}
	sb.WriteString("/_apis/")
	sb.WriteString(path)

	q := url.Values{"api-version": []string{adoAPIv71}}
	for k, v := range params {
		q.Set(k, v)
	}
	sb.WriteByte('?')
	sb.WriteString(q.Encode())
	return sb.String()
}

func (c *ADOClient) do(ctx context.Context, method, project, path string, params map[string]string, contentType string, body any) (json.RawMessage, error) {
	auth, err := c.authHeader()
	if err != nil {
		return nil, err
	}

	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("ado marshal: %w", err)
		}
		bodyReader = bytes.NewReader(b)
	}

	rawURL := c.buildURL(project, path, params)
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("ado build request: %w", err)
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ado %s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNoContent {
		return json.RawMessage("null"), nil
	}

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := string(raw)
		if len(snippet) > bodyLimit {
			snippet = snippet[:bodyLimit] + "…"
		}
		return nil, fmt.Errorf("ado %s %s → HTTP %d: %s", method, path, resp.StatusCode, snippet)
	}

	return json.RawMessage(raw), nil
}
