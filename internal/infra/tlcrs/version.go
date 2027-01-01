package tlcrs

import (
	"fmt"
	"strconv"
	"strings"
)

// MinVersion is the oldest tlc-rs release that ukar-core accepts (CD-INSTALLER-TLC-RS).
// Each later release is accepted. A prerelease of MinVersion is refused.
const MinVersion = "0.3.0"

// MinConformanceVersion is the oldest tlc-rs release supporting strict audit,
// vacuity checks, and structured JSON trace output.
const MinConformanceVersion = "0.10.0"

// semver is a parsed MAJOR.MINOR.PATCH version with an optional prerelease tag.
type semver struct {
	core [3]int
	pre  string
}

func parseSemver(v string) (semver, error) {
	s := strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	var out semver
	if i := strings.IndexByte(s, '-'); i >= 0 {
		s, out.pre = s[:i], s[i+1:]
		if out.pre == "" {
			return semver{}, fmt.Errorf("version %q has an empty prerelease tag", v)
		}
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return semver{}, fmt.Errorf("version %q is not MAJOR.MINOR.PATCH", v)
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || strings.HasPrefix(p, "+") {
			return semver{}, fmt.Errorf("version %q has a part %q that is not a number", v, p)
		}
		out.core[i] = n
	}
	return out, nil
}

// compare gives -1, 0 or 1. A prerelease is older than the release with the same core.
func (a semver) compare(b semver) int {
	for i := range a.core {
		if a.core[i] != b.core[i] {
			if a.core[i] < b.core[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case a.pre == b.pre:
		return 0
	case a.pre == "":
		return 1
	case b.pre == "":
		return -1
	}
	return strings.Compare(a.pre, b.pre)
}

// checkMinVersion refuses a version older than minVersion, or a version it cannot parse.
func checkMinVersion(version, minVersion string) error {
	have, err := parseSemver(version)
	if err != nil {
		return err
	}
	want, err := parseSemver(minVersion)
	if err != nil {
		return fmt.Errorf("minimum version: %w", err)
	}
	if have.compare(want) < 0 {
		return fmt.Errorf("tlc-rs %s is older than the minimum %s", version, minVersion)
	}
	return nil
}
