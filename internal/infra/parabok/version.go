// Package parabok discovers and invokes the external Parabok official plugin binary.
package parabok

import (
	"fmt"
	"strconv"
	"strings"
)

// MinVersion is the oldest Parabok release accepted as an official Ukar plugin.
const MinVersion = "1.1.0"

// EnvBin overrides PATH discovery with an absolute path to the parabok binary.
const EnvBin = "UKAR_PARABOK_BIN"

// InstallHint guides users to install or upgrade Parabok without bundling it in ukar-core.
const InstallHint = "install with: brew install samuraisatoshi/tap/parabok (macOS/Linux) or scoop install samuraisatoshi/parabok (Windows), or set " + EnvBin + " to an absolute binary path"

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
			return semver{}, fmt.Errorf("version %q has invalid numeric part %q", v, p)
		}
		out.core[i] = n
	}
	return out, nil
}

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
	default:
		return strings.Compare(a.pre, b.pre)
	}
}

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
		return fmt.Errorf("parabok %s is older than required %s", version, minVersion)
	}
	return nil
}
