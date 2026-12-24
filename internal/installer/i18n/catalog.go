package i18n

// catalogs maps every supported Locale to its message table. Each table is
// defined in its own file (catalog_en_us.go, catalog_pt_br.go, catalog_es.go)
// to keep any single file from growing unwieldy.
var catalogs = map[Locale]map[Key]string{
	LocaleENUS: enUS,
	LocalePTBR: ptBR,
	LocaleES:   es,
}

// current is the active locale for T(). Defaults to en-US until SetLocale is
// called — main() calls it once at startup, before anything prints.
var current = LocaleENUS

// SetLocale sets the locale T() uses for every subsequent call.
func SetLocale(l Locale) { current = l }

// Current returns the active locale.
func Current() Locale { return current }

// T looks up key in the active locale's catalog. Falls back to en-US if the
// active locale is missing the key (a catalog gap) or isn't one of the
// known locales; falls back to the key itself (never panics, never returns
// "") if even en-US doesn't have it — that's a catalog bug to fix, not
// something that should crash an install.
func T(key Key) string {
	if msgs, ok := catalogs[current]; ok {
		if s, ok := msgs[key]; ok {
			return s
		}
	}
	if s, ok := enUS[key]; ok {
		return s
	}
	return string(key)
}

