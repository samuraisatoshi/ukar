package contract

import (
	"fmt"
	"strconv"
	"strings"
)

// BumpSeverity classifies the magnitude of a contract content change, declared
// by the author at registration time (CD-CONTRACT-B1 infers nothing here —
// this package only enforces that a declared severity produces a strictly
// greater version).
type BumpSeverity string

const (
	BumpMajor BumpSeverity = "major"
	BumpMinor BumpSeverity = "minor"
	BumpPatch BumpSeverity = "patch"
)

// Valid reports whether s is one of the recognised severities.
func (s BumpSeverity) Valid() bool {
	switch s {
	case BumpMajor, BumpMinor, BumpPatch:
		return true
	}
	return false
}

// SemVer is a comparable major.minor.patch version value object.
type SemVer struct {
	Major int
	Minor int
	Patch int
}

// FirstSemVer is the version assigned to a Contract on its first registration.
var FirstSemVer = SemVer{Major: 1, Minor: 0, Patch: 0}

// ParseSemVer parses "major.minor.patch" (an optional leading "v" is accepted).
// Returns ErrInvalidSemVer for any malformed or negative component.
func ParseSemVer(s string) (SemVer, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return SemVer{}, ErrInvalidSemVer
	}
	vals := make([]int, 3)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return SemVer{}, ErrInvalidSemVer
		}
		vals[i] = n
	}
	return SemVer{Major: vals[0], Minor: vals[1], Patch: vals[2]}, nil
}

// String renders the version as "major.minor.patch".
func (v SemVer) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// Compare returns -1, 0, or 1 as v is less than, equal to, or greater than other.
func (v SemVer) Compare(other SemVer) int {
	switch {
	case v.Major != other.Major:
		return signOf(v.Major - other.Major)
	case v.Minor != other.Minor:
		return signOf(v.Minor - other.Minor)
	case v.Patch != other.Patch:
		return signOf(v.Patch - other.Patch)
	default:
		return 0
	}
}

func signOf(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	default:
		return 0
	}
}

// Bump returns the next version for the given severity: major resets
// minor/patch to 0, minor resets patch to 0, patch only increments patch.
// Returns ErrInvalidBumpSeverity for an unrecognised severity. The result is
// always strictly greater than v (guaranteed by construction, not just checked).
func (v SemVer) Bump(severity BumpSeverity) (SemVer, error) {
	switch severity {
	case BumpMajor:
		return SemVer{Major: v.Major + 1, Minor: 0, Patch: 0}, nil
	case BumpMinor:
		return SemVer{Major: v.Major, Minor: v.Minor + 1, Patch: 0}, nil
	case BumpPatch:
		return SemVer{Major: v.Major, Minor: v.Minor, Patch: v.Patch + 1}, nil
	default:
		return SemVer{}, ErrInvalidBumpSeverity
	}
}
