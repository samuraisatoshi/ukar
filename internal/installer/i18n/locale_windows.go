//go:build windows

package i18n

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// detectOSLocale queries the current user's UI language via
// GetUserDefaultLocaleName (kernel32.dll). Windows has no LANG/LC_ALL
// convention — this is the native equivalent, returning a BCP-47-compatible
// name like "pt-BR"/"es-ES"/"en-US" directly (no POSIX-style normalization
// needed, unlike detectOSLocale on Unix).
func detectOSLocale() string {
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultLocaleName")
	if err := proc.Find(); err != nil {
		return ""
	}

	// LOCALE_NAME_MAX_LENGTH per the Windows API contract.
	buf := make([]uint16, 85)
	ret, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if ret == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

