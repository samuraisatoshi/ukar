package docsummary

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Fakes: one per port. Each is used by one compile-time assertion, so a change of a port breaks the build here first.

type fakeReader struct{}

func (fakeReader) Read(context.Context, string) (Source, error) { return Source{}, ErrSourceNotFound }

type fakeExtractor struct{}

func (fakeExtractor) Supports(SourceKind) bool          { return true }
func (fakeExtractor) Extract(string) ([]Section, error) { return nil, nil }

type fakeModel struct{}

func (fakeModel) Generate(context.Context, ModelRequest) (string, error) { return "", ErrModelFailed }
func (fakeModel) Name() string                                           { return "fake" }

type fakeCache struct{}

func (fakeCache) Get(context.Context, CacheKey) (Summary, bool, error) { return Summary{}, false, nil }
func (fakeCache) Put(context.Context, CacheKey, Summary) error         { return nil }

type fakeStyle struct{}

func (fakeStyle) Check(string) StyleReport { return StyleReport{} }

type fakeSensitive struct{}

func (fakeSensitive) Match(string) (string, bool) { return "", false }

type fakeMasker struct{}

func (fakeMasker) Mask(t string) string { return t }

type fakeEgress struct{}

func (fakeEgress) Allow(string) error { return nil }

var (
	_ SourceReader     = fakeReader{}
	_ SectionExtractor = fakeExtractor{}
	_ SummaryModel     = fakeModel{}
	_ SummaryCache     = fakeCache{}
	_ StyleChecker     = fakeStyle{}
	_ SensitiveMatcher = fakeSensitive{}
	_ SecretMasker     = fakeMasker{}
	_ EgressPolicy     = fakeEgress{}
)

// Interface segregation: no port has more than 3 methods, and each has at least 1.
func TestPortsAreSmall(t *testing.T) {
	ports := map[string]reflect.Type{
		"SourceReader":     reflect.TypeOf((*SourceReader)(nil)).Elem(),
		"SectionExtractor": reflect.TypeOf((*SectionExtractor)(nil)).Elem(),
		"SummaryModel":     reflect.TypeOf((*SummaryModel)(nil)).Elem(),
		"SummaryCache":     reflect.TypeOf((*SummaryCache)(nil)).Elem(),
		"StyleChecker":     reflect.TypeOf((*StyleChecker)(nil)).Elem(),
		"SensitiveMatcher": reflect.TypeOf((*SensitiveMatcher)(nil)).Elem(),
		"SecretMasker":     reflect.TypeOf((*SecretMasker)(nil)).Elem(),
		"EgressPolicy":     reflect.TypeOf((*EgressPolicy)(nil)).Elem(),
	}
	if len(ports) != 8 {
		t.Fatalf("the design has 8 ports, the test lists %d", len(ports))
	}
	for name, typ := range ports {
		if n := typ.NumMethod(); n < 1 || n > 3 {
			t.Errorf("%s has %d methods, the limit is 3", name, n)
		}
	}
}

// A port mentions no HTTP, no Ollama and no file system type in its method signatures.
func TestPortsMentionNoAdapterType(t *testing.T) {
	for _, typ := range []reflect.Type{
		reflect.TypeOf((*SourceReader)(nil)).Elem(), reflect.TypeOf((*SummaryModel)(nil)).Elem(), reflect.TypeOf((*SummaryCache)(nil)).Elem(),
	} {
		for i := 0; i < typ.NumMethod(); i++ {
			sig := typ.Method(i).Type.String()
			for _, banned := range []string{"http.", "ollama", "os.", "fs.", "sql."} {
				if strings.Contains(sig, banned) {
					t.Errorf("%s.%s mentions %q: %s", typ.Name(), typ.Method(i).Name, banned, sig)
				}
			}
		}
	}
}

func TestSentinelErrorsSurviveWrapping(t *testing.T) {
	sentinels := []error{ErrSensitiveSource, ErrEgressDenied, ErrModelFailed, ErrSourceNotFound, ErrOutsideWorkspace}
	for i, e := range sentinels {
		wrapped := fmt.Errorf("read .env: %w", e)
		for j, other := range sentinels {
			if got := errors.Is(wrapped, other); got != (i == j) {
				t.Errorf("errors.Is(wrap(%v), %v) = %v", e, other, got)
			}
		}
	}
}

func TestNewModelRequest(t *testing.T) {
	cases := []struct {
		name  string
		model string
		prmpt string
		toks  int
		temp  float64
		field string
	}{
		{"valid", "gemma4:12b-mlx", "Summarize.", 300, 0, ""},
		{"upper limits", "m", "p", MaxModelTokens, MaxModelTemperature, ""},
		{"no model", "", "p", 300, 0, "no model"},
		{"no prompt", "m", "", 300, 0, "no prompt"},
		{"zero tokens", "m", "p", 0, 0, "max tokens"},
		{"too many tokens", "m", "p", MaxModelTokens + 1, 0, "max tokens"},
		{"negative temperature", "m", "p", 300, -0.1, "temperature"},
		{"hot temperature", "m", "p", 300, 2.5, "temperature"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := NewModelRequest(tc.model, "sys", tc.prmpt, tc.toks, tc.temp, 7)
			if tc.field != "" {
				wantInvalid(t, err, tc.field)
				return
			}
			if err != nil || r.Model() != tc.model || r.Prompt() != tc.prmpt || r.Seed() != 7 || r.System() != "sys" || r.MaxTokens() != tc.toks || r.Temperature() != tc.temp {
				t.Fatalf("got %+v, %v", r, err)
			}
		})
	}
}

func TestNewCacheKey(t *testing.T) {
	k, err := NewCacheKey(abcHash)
	if err != nil || k.String() != abcHash {
		t.Fatalf("valid key: %v %v", k, err)
	}
	for _, bad := range []string{"", "abc", strings.ToUpper(abcHash)} {
		_, err := NewCacheKey(bad)
		wantInvalid(t, err, "cache key")
	}
}

func TestStyleReport(t *testing.T) {
	if !(StyleReport{}).OK() || (StyleReport{Violations: 1}).OK() {
		t.Fatal("a report is ok exactly when it has no violation")
	}
}
