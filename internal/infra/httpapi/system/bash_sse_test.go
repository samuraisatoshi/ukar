package syshttp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSanitizeOutput(t *testing.T) {
	cases := []struct {
		name   string
		in     string
		secret string
	}{
		{"aws access key", "creds AKIAIOSFODNN7EXAMPLE rotated", "AKIAIOSFODNN7EXAMPLE"},
		{"bearer token", "Authorization: Bearer abc.def-GHI_123", "abc.def-GHI_123"},
		{"password kv", "DB_PASSWORD=hunter2pass", "hunter2pass"},
		{"token kv", "api_key: sk-live-0123456789", "sk-live-0123456789"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := SanitizeOutput(c.in)
			if strings.Contains(got, c.secret) {
				t.Errorf("secret leaked: %q", got)
			}
			if !strings.Contains(got, redacted) {
				t.Errorf("expected %s marker, got %q", redacted, got)
			}
		})
	}
}

func TestSanitizeOutput_PreservesNonSecret(t *testing.T) {
	in := "build succeeded in 1.2s"
	if got := SanitizeOutput(in); got != in {
		t.Errorf("non-secret text altered: %q", got)
	}
}

func TestBashSSEHandler_StreamsEcho(t *testing.T) {
	rec := runBash(t, "echo hello")
	if rec.Code != http.StatusOK {
		t.Fatalf("status: want 200, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("content-type: want text/event-stream, got %q", ct)
	}
	if !strings.Contains(rec.Body.String(), "data: hello\n\n") {
		t.Errorf("expected SSE data frame, got %q", rec.Body.String())
	}
}

func TestBashSSEHandler_SanitizesStreamedSecret(t *testing.T) {
	rec := runBash(t, "echo AKIAIOSFODNN7EXAMPLE")
	if strings.Contains(rec.Body.String(), "AKIAIOSFODNN7EXAMPLE") {
		t.Errorf("secret leaked through stream: %q", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), redacted) {
		t.Errorf("expected redaction in stream, got %q", rec.Body.String())
	}
}

func TestBashSSEHandler_MissingCmd(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/workspace/bash", nil)
	rec := httptest.NewRecorder()
	BashSSEHandler()(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("want 400 for missing cmd, got %d", rec.Code)
	}
}

func runBash(t *testing.T, cmd string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/workspace/bash?cmd="+url.QueryEscape(cmd), nil)
	rec := httptest.NewRecorder()
	BashSSEHandler()(rec, req)
	return rec
}
