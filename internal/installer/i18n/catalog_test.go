package i18n

import "testing"

func TestTReturnsActiveLocaleString(t *testing.T) {
	orig := current
	defer SetLocale(orig)

	SetLocale(LocalePTBR)
	if got, want := T(KeyFlagLang), ptBR[KeyFlagLang]; got != want {
		t.Errorf("T(KeyFlagLang) = %q, want %q", got, want)
	}
}

func TestTFallsBackToEnUSOnCatalogGap(t *testing.T) {
	orig := current
	defer SetLocale(orig)

	const testKey Key = "test.only_in_en_us"
	enUS[testKey] = "en-us value"
	defer delete(enUS, testKey)

	SetLocale(LocalePTBR) // ptBR never gets this key
	if got := T(testKey); got != "en-us value" {
		t.Errorf("T(%q) with ptBR active = %q, want fallback to en-US %q", testKey, got, "en-us value")
	}
}

func TestTFallsBackToKeyWhenEvenEnUSMissesIt(t *testing.T) {
	const testKey Key = "test.nowhere"
	if got := T(testKey); got != string(testKey) {
		t.Errorf("T(%q) = %q, want the raw key back (never panic, never empty)", testKey, got)
	}
}

func TestTFallsBackToEnUSForUnknownLocale(t *testing.T) {
	orig := current
	defer SetLocale(orig)

	SetLocale(Locale("xx-unknown"))
	if got, want := T(KeyFlagLang), enUS[KeyFlagLang]; got != want {
		t.Errorf("T(KeyFlagLang) with unknown locale active = %q, want en-US %q", got, want)
	}
}
