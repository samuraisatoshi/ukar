//go:build !windows

package i18n

import "os"

// detectOSLocale reads the POSIX locale environment variables in their
// standard precedence: LC_ALL overrides everything, LC_MESSAGES governs
// message-catalog language specifically, LANG is the catch-all default.
func detectOSLocale() string {
	for _, env := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(env); v != "" {
			return v
		}
	}
	return ""
}

