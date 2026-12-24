package installer

import (
	"errors"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

// pkgIDs maps one logical package to each supported package manager's id.
// Empty id = not installable via that manager.
type pkgIDs struct {
	Brew   string
	Winget string
	Choco  string
	Apt    string
	Dnf    string
	Pacman string
}

// DetectPkgManagerFull extends DetectPkgManager with Chocolatey fallback on
// Windows (winget preferred, choco accepted — parity with install.ps1).
func DetectPkgManagerFull(r Runner) PkgManager {
	pm := DetectPkgManager()
	if DetectOS() == OSWindows && !r.LookPath("winget") {
		if r.LookPath("choco") {
			return PkgChoco
		}
		return PkgNone
	}
	return pm
}

// installPkg installs one package via the detected manager. Returns the
// command output for step detail; fails with context when no manager applies.
func installPkg(r Runner, pm PkgManager, ids pkgIDs) (string, error) {
	switch pm {
	case PkgBrew:
		if ids.Brew == "" {
			return "", fmt.Errorf(i18n.T(i18n.KeyPkgNoMappingTemplate), "brew")
		}
		return r.Run("brew", "install", ids.Brew)
	case PkgWinget:
		if ids.Winget == "" {
			return "", fmt.Errorf(i18n.T(i18n.KeyPkgNoMappingTemplate), "winget")
		}
		return r.Run("winget", "install", "--id", ids.Winget,
			"--accept-package-agreements", "--accept-source-agreements", "-e",
			"--disable-interactivity")
	case PkgChoco:
		if ids.Choco == "" {
			return "", fmt.Errorf(i18n.T(i18n.KeyPkgNoMappingTemplate), "choco")
		}
		return r.Run("choco", "install", ids.Choco, "-y")
	case PkgApt:
		if ids.Apt == "" {
			return "", fmt.Errorf(i18n.T(i18n.KeyPkgNoMappingTemplate), "apt-get")
		}
		return r.Run("sudo", "apt-get", "install", "-y", ids.Apt)
	case PkgDnf:
		if ids.Dnf == "" {
			return "", fmt.Errorf(i18n.T(i18n.KeyPkgNoMappingTemplate), "dnf")
		}
		return r.Run("sudo", "dnf", "install", "-y", ids.Dnf)
	case PkgPacman:
		if ids.Pacman == "" {
			return "", fmt.Errorf(i18n.T(i18n.KeyPkgNoMappingTemplate), "pacman")
		}
		return r.Run("sudo", "pacman", "-S", "--noconfirm", ids.Pacman)
	default:
		return "", errors.New(i18n.T(i18n.KeyNoPkgManagerAvailable))
	}
}
