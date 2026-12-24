package webui_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	appcred "github.com/samuraisatoshi/ukar/internal/app/azurecred"
	domain "github.com/samuraisatoshi/ukar/internal/domain/azurecred"
	"github.com/samuraisatoshi/ukar/internal/infra/webui"
)

// memCredentialStore is an in-memory CredentialStore for tests.
type memCredentialStore struct {
	data map[string]string
}

func newMemCredentialStore() *memCredentialStore {
	return &memCredentialStore{data: make(map[string]string)}
}

func (m *memCredentialStore) Get(account string) (string, error) {
	v, ok := m.data[account]
	if !ok {
		return "", domain.ErrStoreNotFound
	}
	return v, nil
}

func (m *memCredentialStore) Set(account string, value string) error {
	m.data[account] = value
	return nil
}

func (m *memCredentialStore) Delete(account string) error {
	delete(m.data, account)
	return nil
}

// newCredentialTestServer builds an httptest.Server wired to a real
// CredentialService backed by memCredentialStore.
func newCredentialTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	return newCredentialTestServerWithStore(t, newMemCredentialStore())
}

// newCredentialTestServerWithStore is newCredentialTestServer over a store the
// test supplies, so it can read back what was written or make writes fail.
func newCredentialTestServerWithStore(t *testing.T, store domain.CredentialStore) *httptest.Server {
	t.Helper()
	svc := appcred.NewCredentialService(
		map[domain.CredentialType]domain.CredentialProvider{},
		store,
	)
	mux := http.NewServeMux()
	webui.NewCredentialUIHandlers(svc, "TestOrg").Register(mux)
	return httptest.NewServer(mux)
}

// TestCredentialStoreHandler_XSSEscaping verifies that when a credential value
// containing HTML special characters is stored, the response body contains the
// HTML-escaped representation and NOT the raw markup.
// This documents the false-positive finding CD-830 (CWE-79): the masked output
// is derived from the credential VALUE, not the account field, and it is
// additionally wrapped in template.HTMLEscapeString before writing.
func TestCredentialStoreHandler_XSSEscaping(t *testing.T) {
	srv := newCredentialTestServer(t)
	defer srv.Close()

	// A credential value with HTML injection payload.
	// domain.Mask will keep first-4 + *** + last-4 chars of this value.
	// The value is long enough (>8 chars) so Mask returns a non-trivial string.
	// The first 4 chars are "<scr" and last 4 are "t>;" — both contain HTML specials.
	xssValue := `<script>alert(1)</script>;`

	form := url.Values{}
	form.Set("account", "pat/TestOrg")
	form.Set("value", xssValue)

	resp, err := http.PostForm(srv.URL+"/ui/api/credentials/store", form)
	if err != nil {
		t.Fatalf("POST /ui/api/credentials/store: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200 got %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	bodyStr := string(body)

	// The raw script tag must never appear in the response.
	if strings.Contains(bodyStr, "<script>") {
		t.Errorf("XSS: response contains unescaped <script> tag: %q", bodyStr)
	}

	// The escaped form must be present (masked value contains first 4 chars of xssValue).
	// domain.Mask("<script>alert(1)</script>;") → "<scr***pt>;" → escaped → "&lt;scr***pt&gt;;"
	if !strings.Contains(bodyStr, "&lt;") {
		t.Errorf("expected HTML-escaped output (&lt;) in response body: %q", bodyStr)
	}

	// The response must confirm storage.
	if !strings.Contains(bodyStr, "Stored") {
		t.Errorf("expected 'Stored' confirmation in response body: %q", bodyStr)
	}
}

// TestCredentialStoreHandler_AccountNotReflected verifies that the account field
// (user-controlled form input) is never reflected in the response body.
// This is the precise data-flow Snyk flagged: account → Store → masked → w.Write.
// Store() only masks the credential VALUE, so account never enters the response.
func TestCredentialStoreHandler_AccountNotReflected(t *testing.T) {
	srv := newCredentialTestServer(t)
	defer srv.Close()

	xssAccount := `<img src=x onerror=alert(2)>`

	form := url.Values{}
	form.Set("account", xssAccount)
	form.Set("value", "averylongcredentialvalue12345")

	resp, err := http.PostForm(srv.URL+"/ui/api/credentials/store", form)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	bodyStr := string(body)

	// The account value must never appear in the response — escaped or raw.
	if strings.Contains(bodyStr, "img") || strings.Contains(bodyStr, "onerror") {
		t.Errorf("account field reflected in response: %q", bodyStr)
	}
}

// failingCredentialStore fails every write the way the keychain adapter does:
// the error text carries the account it was asked to write.
type failingCredentialStore struct{ memCredentialStore }

func (f *failingCredentialStore) Set(account string, _ string) error {
	return fmt.Errorf("keyring set %q: store unavailable", account)
}

func postCredentialForm(t *testing.T, srvURL, account, value string) (int, string) {
	t.Helper()
	form := url.Values{}
	form.Set("account", account)
	form.Set("value", value)
	resp, err := http.PostForm(srvURL+"/ui/api/credentials/store", form)
	if err != nil {
		t.Fatalf("POST /ui/api/credentials/store: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp.StatusCode, string(body)
}

// TestCredentialStoreHandler_AccountStoredAsTyped verifies the key written to the
// store is the text typed (surrounding whitespace trimmed), not an HTML-escaped form.
func TestCredentialStoreHandler_AccountStoredAsTyped(t *testing.T) {
	cases := []struct{ name, typed, want string }{
		{"quote", `pat/O"Brien`, `pat/O"Brien`},
		{"apostrophe", `pat/O'Brien`, `pat/O'Brien`},
		{"ampersand", `pat/A&B`, `pat/A&B`},
		{"angle brackets", `pat/<org>`, `pat/<org>`},
		{"plain unchanged", `pat/example-org`, `pat/example-org`},
		{"surrounding whitespace trimmed", "  pat/example-org  ", `pat/example-org`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newMemCredentialStore()
			srv := newCredentialTestServerWithStore(t, store)
			defer srv.Close()

			status, body := postCredentialForm(t, srv.URL, tc.typed, "averylongcredentialvalue12345")
			if status != http.StatusOK {
				t.Fatalf("want 200 got %d: %q", status, body)
			}
			if len(store.data) != 1 {
				t.Fatalf("want exactly one stored key, got %v", store.data)
			}
			if _, ok := store.data[tc.want]; !ok {
				t.Errorf("key %q not stored; stored keys: %v", tc.want, store.data)
			}
		})
	}
}

// TestCredentialStoreHandler_MarkupInEveryFieldIsNeverRaw posts markup in both
// form fields, on success and on a store failure whose error text carries the
// account: the response must never contain the markup unescaped.
func TestCredentialStoreHandler_MarkupInEveryFieldIsNeverRaw(t *testing.T) {
	const account = `<img src=x onerror=alert(3)>&"'`
	const value = `<script>alert(4)</script>;`
	raw := []string{"<img", "<script", "onerror=alert(3)>", "alert(4)</script>"}

	t.Run("success", func(t *testing.T) {
		srv := newCredentialTestServerWithStore(t, newMemCredentialStore())
		defer srv.Close()
		status, body := postCredentialForm(t, srv.URL, account, value)
		if status != http.StatusOK {
			t.Fatalf("want 200 got %d: %q", status, body)
		}
		for _, frag := range raw {
			if strings.Contains(body, frag) {
				t.Errorf("raw markup %q in response: %q", frag, body)
			}
		}
		if strings.Contains(body, "onerror") {
			t.Errorf("account reflected on the success path: %q", body)
		}
	})

	t.Run("store failure", func(t *testing.T) {
		srv := newCredentialTestServerWithStore(t, &failingCredentialStore{*newMemCredentialStore()})
		defer srv.Close()
		status, body := postCredentialForm(t, srv.URL, account, value)
		if status != http.StatusInternalServerError {
			t.Fatalf("want 500 got %d: %q", status, body)
		}
		for _, frag := range raw {
			if strings.Contains(body, frag) {
				t.Errorf("raw markup %q in error response: %q", frag, body)
			}
		}
		if !strings.Contains(body, "&lt;img") {
			t.Errorf("expected the account escaped once in the error text: %q", body)
		}
		if strings.Contains(body, "&amp;lt;") {
			t.Errorf("account escaped twice in the error text: %q", body)
		}
	})
}
