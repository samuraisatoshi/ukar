package docsummary

import (
	"regexp"
	"testing"
)

// ckInput holds the six inputs of a cache key.
type ckInput struct {
	hash                      SourceHash
	typ                       SummaryType
	model, prompt, lang, need string
}

func ckBase() ckInput {
	return ckInput{HashOf("source text"), TypeOverview, "gemma4:12b-mlx", "v1", "en", "cache rules"}
}

func ckMust(t *testing.T, in ckInput) CacheKey {
	t.Helper()
	k, err := DeriveCacheKey(in.hash, in.typ, in.model, in.prompt, in.lang, in.need)
	if err != nil {
		t.Fatalf("derive %+v: %v", in, err)
	}
	return k
}

func TestDeriveCacheKeyIsStable(t *testing.T) {
	a, b := ckMust(t, ckBase()), ckMust(t, ckBase())
	if a != b {
		t.Fatalf("equal inputs gave two keys: %s and %s", a, b)
	}
}

func TestDeriveCacheKeyChangesWithEachInput(t *testing.T) {
	base := ckMust(t, ckBase())
	cases := []struct {
		name   string
		change func(in *ckInput)
	}{
		{"source hash", func(in *ckInput) { in.hash = HashOf("source text.") }},
		{"type", func(in *ckInput) { in.typ = TypeFit }},
		{"model", func(in *ckInput) { in.model = "other-model" }},
		{"prompt version", func(in *ckInput) { in.prompt = "v2" }},
		{"language", func(in *ckInput) { in.lang = "pt" }},
		{"need", func(in *ckInput) { in.need = "other need" }},
	}
	seen := map[CacheKey]string{base: "base"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := ckBase()
			tc.change(&in)
			k := ckMust(t, in)
			if prev, dup := seen[k]; dup {
				t.Fatalf("changing the %s gave the key of %q", tc.name, prev)
			}
			seen[k] = tc.name
		})
	}
}

func TestDeriveCacheKeyFieldBordersDoNotShift(t *testing.T) {
	cases := []struct {
		name string
		a, b func(in *ckInput)
	}{
		{"model and prompt",
			func(in *ckInput) { in.model, in.prompt = "ab", "c" },
			func(in *ckInput) { in.model, in.prompt = "a", "bc" }},
		{"prompt and language",
			func(in *ckInput) { in.prompt, in.lang = "v1e", "n" },
			func(in *ckInput) { in.prompt, in.lang = "v1", "en" }},
		{"language and need",
			func(in *ckInput) { in.lang, in.need = "en", "x" },
			func(in *ckInput) { in.lang, in.need = "e", "nx" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, b := ckBase(), ckBase()
			tc.a(&a)
			tc.b(&b)
			if ckMust(t, a) == ckMust(t, b) {
				t.Fatalf("%+v and %+v gave the same key", a, b)
			}
		})
	}
}

func TestDeriveCacheKeyTrimsTextAndLowersLanguage(t *testing.T) {
	padded := ckBase()
	padded.model = "  " + padded.model + "\n"
	padded.prompt = "\tv1 "
	padded.lang = " EN "
	padded.need = "  cache rules\n"
	if ckMust(t, padded) != ckMust(t, ckBase()) {
		t.Fatalf("padding or case of %+v changed the key", padded)
	}
}

func TestDeriveCacheKeyRejectsBadInput(t *testing.T) {
	cases := []struct {
		name  string
		input ckInput
		field string
	}{
		{"empty hash", ckInput{SourceHash{}, TypeOverview, "m", "v1", "en", "n"}, "source hash"},
		{"empty type", ckInput{HashOf("x"), "", "m", "v1", "en", "n"}, "type"},
		{"unknown type", ckInput{HashOf("x"), SummaryType("digest"), "m", "v1", "en", "n"}, "digest"},
		{"upper case type", ckInput{HashOf("x"), SummaryType("Overview"), "m", "v1", "en", "n"}, "Overview"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := tc.input
			k, err := DeriveCacheKey(in.hash, in.typ, in.model, in.prompt, in.lang, in.need)
			wantInvalid(t, err, tc.field)
			if k != (CacheKey{}) {
				t.Fatalf("an error came with the key %s", k)
			}
		})
	}
}

func TestDeriveCacheKeyIsLowerHex64(t *testing.T) {
	k := ckMust(t, ckBase())
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(k.String()) {
		t.Fatalf("key %q is not 64 lower case hex characters", k)
	}
	if back, err := NewCacheKey(k.String()); err != nil || back != k {
		t.Fatalf("NewCacheKey does not accept the key: %v", err)
	}
}

func TestDeriveCacheKeyAllowsEmptyTextFields(t *testing.T) {
	in := ckInput{HashOf("x"), TypeSections, "", "", "", ""}
	if ckMust(t, in) == ckMust(t, ckBase()) {
		t.Fatal("empty text fields gave the key of full fields")
	}
}
