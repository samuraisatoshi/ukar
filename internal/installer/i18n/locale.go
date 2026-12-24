package i18n

import (
	"strings"

	"golang.org/x/text/language"
)

// Locale identifies one of the three languages the installer supports.
type Locale string

const (
	LocalePTBR Locale = "pt-BR"
	LocaleENUS Locale = "en-US" // fallback: used whenever detection fails or
	// the resolved locale isn't one of the three supported below.
	LocaleES Locale = "es"
)

// supportedTags and tagToLocale stay index-aligned: supportedTags[i] is the
// BCP-47 tag language.NewMatcher matches against, tagToLocale[i] is the
// Locale it resolves to. AmericanEnglish is listed first so it's also the
// Matcher's zero-value/default result.
var supportedTags = []language.Tag{
	language.AmericanEnglish,
	language.BrazilianPortuguese,
	language.Spanish,
}

var tagToLocale = []Locale{LocaleENUS, LocalePTBR, LocaleES}

var matcher = language.NewMatcher(supportedTags)

// ParseLocale narrows an arbitrary string (a --lang flag value, an env var
// like LANG/LC_ALL, or a Windows locale name) to a supported Locale via
// closest BCP-47 match. Anything unparseable or not close to one of the 3
// supported languages falls back to LocaleENUS — never an error, since this
// only ever affects which strings are printed, never control flow.
func ParseLocale(s string) Locale {
	tag, err := language.Parse(normalizeTag(s))
	if err != nil {
		return LocaleENUS
	}
	_, index, _ := matcher.Match(tag)
	return tagToLocale[index]
}

// normalizeTag turns POSIX-style locale strings (pt_BR.UTF-8, es_ES@euro)
// into a form language.Parse accepts (pt-BR, es-ES) by stripping the
// encoding/modifier suffixes POSIX allows and BCP-47 doesn't, and swapping
// the territory separator.
func normalizeTag(s string) string {
	s = strings.SplitN(s, ".", 2)[0]
	s = strings.SplitN(s, "@", 2)[0]
	return strings.ReplaceAll(s, "_", "-")
}

// DetectLocale resolves the OS locale into one of the 3 supported languages.
// "C"/"POSIX" (the POSIX default when no locale is configured at all, on
// Unix) and an empty result (detectOSLocale found nothing — e.g. Windows
// without an LC_ALL/LANG convention, or the API call failing) both fall
// back to en-US directly, without going through ParseLocale (which would
// itself error on "C"/"" and fall back the same way — this is just explicit
// about why, rather than relying on Parse's error path for a case that isn't
// really a parse failure).
func DetectLocale() Locale {
	raw := detectOSLocale()
	if raw == "" || raw == "C" || raw == "POSIX" {
		return LocaleENUS
	}
	return ParseLocale(raw)
}

