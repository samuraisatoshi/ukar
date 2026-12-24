package docsummary

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// Parameters that every model handler shares: the seed, the sampling that the Gemma 4 family asks for
// (temperature 1.0, top_p 0.95, top_k 64) and a size cap for the source. A thinking model can loop in its
// reasoning under greedy decoding (temperature 0), so the temperature is not 0.
const (
	modelTemperature     = 1.0
	modelTopP            = 0.95
	modelTopK            = 64
	modelSeed            = 7
	maxPromptSourceRunes = 60000
)

// checkLang accepts the empty language and English. Any other language waits for the second delivery.
func checkLang(lang string) error {
	if lang == "" || strings.EqualFold(lang, "en") {
		return nil
	}
	return fmt.Errorf("%w: language %q is not supported in the first delivery, use en", ds.ErrInvalid, lang)
}

// checkSourceSize refuses a source that is too large for one prompt. It never cuts the text.
func checkSourceSize(src ds.Source) error {
	if n := utf8.RuneCountInString(src.Text()); n > maxPromptSourceRunes {
		return fmt.Errorf("%w: source %s has %d characters, the first delivery accepts at most %d; a larger document waits for the second delivery",
			ds.ErrInvalid, src.Ref(), n, maxPromptSourceRunes)
	}
	return nil
}

// stripCodeFence trims spaces and removes one surrounding ``` or ```json fence.
func stripCodeFence(s string) string {
	t := strings.TrimSpace(s)
	if len(t) < 6 || !strings.HasPrefix(t, "```") || !strings.HasSuffix(t, "```") {
		return t
	}
	inner := t[3 : len(t)-3]
	if rest, ok := strings.CutPrefix(inner, "json"); ok && (rest == "" || !unicode.IsLetter(rune(rest[0]))) {
		inner = rest
	}
	return strings.TrimSpace(inner)
}

// decodeStrict reads exactly one JSON value into dst. An unknown field and any trailing data are errors.
func decodeStrict(raw string, dst any) error {
	dec := json.NewDecoder(strings.NewReader(stripCodeFence(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("the answer is not one valid JSON value of the expected shape: %w", err)
	}
	_, err := dec.Token()
	switch {
	case errors.Is(err, io.EOF):
		return nil
	case err == nil:
		return errors.New("the answer has data after the first JSON value")
	}
	return fmt.Errorf("the answer has data after the first JSON value: %w", err)
}
