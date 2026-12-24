package i18n

import "testing"

// allKeys collects every Key referenced by the en-US catalog (the
// documented fallback and therefore the catalog that must never be
// missing one) plus any key any other catalog happens to define, so a
// typo'd key added to only one locale still gets caught.
func allKeysAcrossCatalogs() map[Key]bool {
	keys := map[Key]bool{}
	for _, catalog := range catalogs {
		for k := range catalog {
			keys[k] = true
		}
	}
	return keys
}

// TestEveryLocaleHasEveryKey guards against the exact class of bug this
// guards against: a new user-facing string added to en-US (or any locale)
// without populating the others, silently falling back to en-US text in a
// pt-BR/es session (acceptable for a true gap, not for a forgotten entry).
func TestEveryLocaleHasEveryKey(t *testing.T) {
	keys := allKeysAcrossCatalogs()
	for locale, catalog := range catalogs {
		for k := range keys {
			if _, ok := catalog[k]; !ok {
				t.Errorf("locale %v is missing key %q (present in another catalog)", locale, k)
			}
		}
	}
}
