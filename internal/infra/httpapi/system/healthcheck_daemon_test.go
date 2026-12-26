package syshttp

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestProbeDaemon_Statuses(t *testing.T) {
	t.Run("release binary ok", func(t *testing.T) {
		t.Setenv("UKAR_EXPECTED_BIN", "")
		h := NewHealthcheckHandlers("").WithVersion("v1.17.0")
		h.execPathFn = func() (string, error) { return "/opt/ukar/releases/ukar-core-v1.17.0", nil }
		st := h.probeDaemon(context.Background())
		if st.Status != "ok" || !strings.Contains(st.Detail, "version=v1.17.0") {
			t.Fatalf("got status=%q detail=%q", st.Status, st.Detail)
		}
	})

	t.Run("unset version stays ok", func(t *testing.T) {
		t.Setenv("UKAR_EXPECTED_BIN", "")
		h := NewHealthcheckHandlers("")
		h.execPathFn = func() (string, error) { return "/opt/ukar/bin/ukar-core", nil }
		st := h.probeDaemon(context.Background())
		if st.Status != "ok" {
			t.Fatalf("want ok when version unset, got %+v", st)
		}
	})

	t.Run("dev version warns", func(t *testing.T) {
		t.Setenv("UKAR_EXPECTED_BIN", "")
		h := NewHealthcheckHandlers("").WithVersion("dev")
		h.execPathFn = func() (string, error) { return "/opt/ukar/bin/ukar-core", nil }
		st := h.probeDaemon(context.Background())
		if st.Status != "warn" || !strings.Contains(st.Detail, "dev build") {
			t.Fatalf("want warn for dev build, got %+v", st)
		}
	})

	t.Run("dist binary warns", func(t *testing.T) {
		t.Setenv("UKAR_EXPECTED_BIN", "")
		h := NewHealthcheckHandlers("").WithVersion("v1.17.0")
		h.execPathFn = func() (string, error) { return "/tmp/repo/dist/ukar-core", nil }
		st := h.probeDaemon(context.Background())
		if st.Status != "warn" || !strings.Contains(st.Detail, "/dist/") {
			t.Fatalf("want warn for /dist/ binary, got %+v", st)
		}
	})

	t.Run("expected bin mismatch warns", func(t *testing.T) {
		exp := filepath.Join(t.TempDir(), "expected-ukar-core")
		t.Setenv("UKAR_EXPECTED_BIN", exp)
		h := NewHealthcheckHandlers("").WithVersion("v1.17.0")
		h.execPathFn = func() (string, error) { return "/opt/ukar/releases/other", nil }
		st := h.probeDaemon(context.Background())
		if st.Status != "warn" || !strings.Contains(st.Detail, "expected") {
			t.Fatalf("want warn for mismatched UKAR_EXPECTED_BIN, got %+v", st)
		}
	})

	t.Run("executable lookup error warns", func(t *testing.T) {
		t.Setenv("UKAR_EXPECTED_BIN", "")
		h := NewHealthcheckHandlers("").WithVersion("v1.17.0")
		h.execPathFn = func() (string, error) { return "", filepath.ErrBadPattern }
		st := h.probeDaemon(context.Background())
		if st.Status != "warn" || !strings.Contains(st.Detail, "bin=unknown") {
			t.Fatalf("want warn on executable error, got %+v", st)
		}
	})
}
