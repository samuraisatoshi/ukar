package i18n

import "testing"

func TestParseLocale(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want Locale
	}{
		{"pt-BR exact", "pt-BR", LocalePTBR},
		{"posix pt_BR with encoding", "pt_BR.UTF-8", LocalePTBR},
		{"en-US exact", "en-US", LocaleENUS},
		{"es exact", "es", LocaleES},
		{"posix es with modifier", "es_ES@euro", LocaleES},
		{"empty falls back to en-US", "", LocaleENUS},
		{"posix C falls back to en-US", "C", LocaleENUS},
		{"unsupported well-formed tag falls back to en-US", "fr-FR", LocaleENUS},
		{"garbage falls back to en-US", "not a tag!!", LocaleENUS},
		{"unknown subtag falls back to en-US", "xx-XX", LocaleENUS},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ParseLocale(c.in); got != c.want {
				t.Errorf("ParseLocale(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestDetectLocaleFromEnv(t *testing.T) {
	cases := []struct {
		name                       string
		lcAll, lcMessages, lang    string
		want                       Locale
	}{
		{"LC_ALL takes precedence", "pt_BR.UTF-8", "es_ES", "en_US", LocalePTBR},
		{"LC_MESSAGES used when LC_ALL empty", "", "es_ES", "en_US", LocaleES},
		{"LANG used when LC_ALL and LC_MESSAGES empty", "", "", "pt_BR.UTF-8", LocalePTBR},
		{"all empty falls back to en-US", "", "", "", LocaleENUS},
		{"LANG=C falls back to en-US", "", "", "C", LocaleENUS},
		{"LANG=POSIX falls back to en-US", "", "", "POSIX", LocaleENUS},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("LC_ALL", c.lcAll)
			t.Setenv("LC_MESSAGES", c.lcMessages)
			t.Setenv("LANG", c.lang)
			if got := DetectLocale(); got != c.want {
				t.Errorf("DetectLocale() = %q, want %q", got, c.want)
			}
		})
	}
}
