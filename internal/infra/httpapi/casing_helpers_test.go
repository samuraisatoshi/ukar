// Package httpapi_test — unexported wrappers around testutil for ergonomic test usage.
package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/testutil"
)

func mustMarshal(t *testing.T, v any) map[string]any {
	t.Helper()
	return testutil.MustMarshal(t, v)
}

func assertKey(t *testing.T, m map[string]any, key string) {
	t.Helper()
	testutil.AssertKey(t, m, key)
}

func refuseKey(t *testing.T, m map[string]any, key string) {
	t.Helper()
	testutil.RefuseKey(t, m, key)
}

func postJSON(t *testing.T, srv *httptest.Server, path string, body any) *http.Response {
	t.Helper()
	return postJSONWithHeader(t, srv, path, body, "")
}

func postJSONWithHeader(t *testing.T, srv *httptest.Server, path string, body any, wsHeader string) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if wsHeader != "" {
		req.Header.Set("X-Ukar-Workspace", wsHeader)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	return resp
}
