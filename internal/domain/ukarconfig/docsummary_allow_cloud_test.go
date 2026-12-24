package ukarconfig_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/ukarconfig"
)

const keyAllowCloud = "docsummary_allow_cloud"

func TestDocSummaryAllowCloud_DefaultIsFalse(t *testing.T) {
	cfg := ukarconfig.Defaults()
	if cfg.DocSummaryAllowCloud {
		t.Fatal("Defaults().DocSummaryAllowCloud = true, want false")
	}
	got, err := cfg.Get(keyAllowCloud)
	if err != nil {
		t.Fatalf("Get(%q) error: %v", keyAllowCloud, err)
	}
	if got != "false" {
		t.Fatalf("Get(%q) = %q, want \"false\"", keyAllowCloud, got)
	}
}

func TestDocSummaryAllowCloud_ZeroValueIsFalse(t *testing.T) {
	var cfg ukarconfig.UkarConfig
	got, err := cfg.Get(keyAllowCloud)
	if err != nil {
		t.Fatalf("Get(%q) error: %v", keyAllowCloud, err)
	}
	if got != "false" {
		t.Fatalf("zero UkarConfig Get(%q) = %q, want \"false\"", keyAllowCloud, got)
	}
}

func TestDocSummaryAllowCloud_SetTrueThenGet(t *testing.T) {
	cfg := ukarconfig.Defaults()
	if err := cfg.Set(keyAllowCloud, "true"); err != nil {
		t.Fatalf("Set true error: %v", err)
	}
	if !cfg.DocSummaryAllowCloud {
		t.Fatal("field DocSummaryAllowCloud = false after Set true")
	}
	got, err := cfg.Get(keyAllowCloud)
	if err != nil {
		t.Fatalf("Get error: %v", err)
	}
	if got != "true" {
		t.Fatalf("Get(%q) = %q, want \"true\"", keyAllowCloud, got)
	}
}

func TestDocSummaryAllowCloud_SetFalseAfterTrue(t *testing.T) {
	cfg := ukarconfig.Defaults()
	cfg.DocSummaryAllowCloud = true
	if err := cfg.Set(keyAllowCloud, "false"); err != nil {
		t.Fatalf("Set false error: %v", err)
	}
	got, err := cfg.Get(keyAllowCloud)
	if err != nil {
		t.Fatalf("Get error: %v", err)
	}
	if got != "false" {
		t.Fatalf("Get(%q) = %q, want \"false\"", keyAllowCloud, got)
	}
}

func TestDocSummaryAllowCloud_BadValueIsErrorNamingKey(t *testing.T) {
	cfg := ukarconfig.Defaults()
	cfg.DocSummaryAllowCloud = true
	err := cfg.Set(keyAllowCloud, "yes please")
	if err == nil {
		t.Fatal("Set \"yes please\" returned nil error")
	}
	if !strings.Contains(err.Error(), keyAllowCloud) {
		t.Fatalf("error %q does not name the key %q", err, keyAllowCloud)
	}
	if !strings.Contains(err.Error(), "true or false") {
		t.Fatalf("error %q does not say the value must be true or false", err)
	}
	if !errors.Is(err, strconv.ErrSyntax) {
		t.Fatalf("error %q does not wrap the parse error", err)
	}
	if errors.Is(err, ukarconfig.ErrUnknownKey) {
		t.Fatalf("error %q must not be ErrUnknownKey", err)
	}
	if !cfg.DocSummaryAllowCloud {
		t.Fatal("a rejected value changed the stored setting")
	}
}

func TestDocSummaryAllowCloud_EmptyValueIsError(t *testing.T) {
	cfg := ukarconfig.Defaults()
	if err := cfg.Set(keyAllowCloud, ""); err == nil {
		t.Fatal("Set empty value returned nil error")
	}
	if cfg.DocSummaryAllowCloud {
		t.Fatal("an empty value turned the cloud setting on")
	}
}

func TestDocSummaryAllowCloud_KeyIsInKeys(t *testing.T) {
	found := 0
	for _, k := range ukarconfig.Keys() {
		if k == keyAllowCloud {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("Keys() lists %q %d times, want 1", keyAllowCloud, found)
	}
}

func TestDocSummaryAllowCloud_EveryKeyHasGetAndSet(t *testing.T) {
	cfg := ukarconfig.Defaults()
	for _, k := range ukarconfig.Keys() {
		v, err := cfg.Get(k)
		if err != nil {
			t.Fatalf("Get(%q) error: %v", k, err)
		}
		if err := cfg.Set(k, v); err != nil {
			t.Fatalf("Set(%q, %q) error: %v", k, v, err)
		}
	}
}

func TestUnknownKeyIsStillRejected(t *testing.T) {
	cfg := ukarconfig.Defaults()
	for _, k := range []string{"no_such_key", keyAllowCloud + "s", "DocSummary_Allow_Cloud"} {
		if _, err := cfg.Get(k); !errors.Is(err, ukarconfig.ErrUnknownKey) {
			t.Fatalf("Get(%q) error = %v, want ErrUnknownKey", k, err)
		}
		if err := cfg.Set(k, "true"); !errors.Is(err, ukarconfig.ErrUnknownKey) {
			t.Fatalf("Set(%q) error = %v, want ErrUnknownKey", k, err)
		}
	}
}

func TestDocSummaryAllowCloud_ResetRestoresFalse(t *testing.T) {
	cfg := ukarconfig.Defaults()
	if err := cfg.Set(keyAllowCloud, "true"); err != nil {
		t.Fatalf("Set true error: %v", err)
	}
	if err := cfg.Reset(keyAllowCloud); err != nil {
		t.Fatalf("Reset error: %v", err)
	}
	if cfg.DocSummaryAllowCloud {
		t.Fatal("Reset left DocSummaryAllowCloud = true, want false")
	}
}
