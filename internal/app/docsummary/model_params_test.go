package docsummary

import (
	"errors"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// The Gemma 4 family asks for temperature 1.0, top_p 0.95 and top_k 64. Greedy decoding (temperature 0)
// made the model reason without end: it used the whole token budget and wrote no answer.
func TestModelParamsConstants(t *testing.T) {
	temperature, topP, topK, seed, size := modelTemperature, modelTopP, modelTopK, modelSeed, maxPromptSourceRunes
	if temperature != 1.0 || topP != 0.95 || topK != 64 || seed != 7 || size != 60000 {
		t.Fatalf("temperature %v, top_p %v, top_k %d, seed %d, size %d: want 1, 0.95, 64, 7, 60000", temperature, topP, topK, seed, size)
	}
}

func TestNewSampledRequestCarriesTheSamplingAndTheBudget(t *testing.T) {
	req, err := newSampledRequest("m", "system", "prompt", 1234)
	if err != nil {
		t.Fatal(err)
	}
	if req.Model() != "m" || req.System() != "system" || req.Prompt() != "prompt" || req.MaxTokens() != 1234 ||
		req.Temperature() != modelTemperature || req.TopP() != modelTopP || req.TopK() != modelTopK || req.Seed() != modelSeed {
		t.Fatalf("request = %+v: want the arguments, the shared sampling and the seed", req)
	}
	if _, err := newSampledRequest("", "system", "prompt", 1234); err == nil {
		t.Fatal("a request with no model must fail")
	}
}

func TestStripCodeFence(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"plain", `{"a":1}`, `{"a":1}`},
		{"spaces", "  {\"a\":1}\n", `{"a":1}`},
		{"fence", "```\n{\"a\":1}\n```", `{"a":1}`},
		{"json fence", "```json\n{\"a\":1}\n```", `{"a":1}`},
		{"json fence on one line", "```json{\"a\":1}```", `{"a":1}`},
		{"fence with spaces around", "\n ```json\n{\"a\":1}\n``` \n", `{"a":1}`},
		{"json tag only", "```json\n```", ""},
		{"empty fence", "``````", ""},
		{"three backticks", "```", "```"},
		{"opening fence only", "```json\n{\"a\":1}", "```json\n{\"a\":1}"},
		{"backticks inside", `{"a":"` + "```" + `"}`, `{"a":"` + "```" + `"}`},
		{"word after the fence", "```jsonx\n1\n```", "jsonx\n1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := stripCodeFence(c.in); got != c.want {
				t.Fatalf("stripCodeFence(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestDecodeStrict(t *testing.T) {
	type target struct {
		A int `json:"a"`
	}
	ok := []struct{ name, in string }{
		{"plain", `{"a":1}`},
		{"trailing space", "{\"a\":1}\n\n"},
		{"fenced", "```json\n{\"a\":1}\n```"},
	}
	for _, c := range ok {
		t.Run("ok "+c.name, func(t *testing.T) {
			var got target
			if err := decodeStrict(c.in, &got); err != nil || got.A != 1 {
				t.Fatalf("decodeStrict(%q) = %+v, %v: want a = 1 and no error", c.in, got, err)
			}
		})
	}
	bad := []struct{ name, in, want string }{
		{"unknown field", `{"a":1,"b":2}`, "unknown field"},
		{"trailing data", `{"a":1} x`, "after the first JSON value"},
		{"two values", `{"a":1}{"a":2}`, "after the first JSON value"},
		{"two values with a space", `{"a":1} {"a":2}`, "after the first JSON value"},
		{"empty", "", "not one valid JSON value"},
		{"not json", "hello", "not one valid JSON value"},
		{"wrong type", `{"a":"x"}`, "not one valid JSON value"},
	}
	for _, c := range bad {
		t.Run("error "+c.name, func(t *testing.T) {
			var got target
			err := decodeStrict(c.in, &got)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("decodeStrict(%q) error = %v, want it to say %q", c.in, err, c.want)
			}
		})
	}
}

func TestCheckLang(t *testing.T) {
	for _, lang := range []string{"", "en", "EN", "En"} {
		if err := checkLang(lang); err != nil {
			t.Errorf("checkLang(%q) = %v, want no error", lang, err)
		}
	}
	for _, lang := range []string{"pt", "en-US", " en", "fr"} {
		err := checkLang(lang)
		if !errors.Is(err, ds.ErrInvalid) || !strings.Contains(err.Error(), "not supported in the first delivery") {
			t.Errorf("checkLang(%q) = %v, want ErrInvalid that says the language is not supported", lang, err)
		}
	}
}

func TestCheckSourceSize(t *testing.T) {
	big := func(text string) ds.Source { return overviewSource(t, text) }
	if err := checkSourceSize(big(strings.Repeat("a", maxPromptSourceRunes))); err != nil {
		t.Fatalf("a source of exactly the maximum: %v", err)
	}
	// 60000 runes of 2 bytes each: the size counts runes, not bytes.
	if err := checkSourceSize(big(strings.Repeat("é", maxPromptSourceRunes))); err != nil {
		t.Fatalf("a source of 60000 two-byte runes: %v", err)
	}
	err := checkSourceSize(big(strings.Repeat("a", maxPromptSourceRunes+1)))
	if !errors.Is(err, ds.ErrInvalid) {
		t.Fatalf("error = %v, want ErrInvalid", err)
	}
	for _, want := range []string{overviewRef, "60001", "60000", "second delivery"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not say %q", err, want)
		}
	}
}
