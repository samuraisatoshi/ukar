package secsurface

// edge_auth.go — the server-edge auth wrappers that a repo declares (CD-SECSURF-EDGE-AUTH).
// Spec: obsidian-vault/12-Scope-Docs/CD-SECSURF-EDGE-AUTH.md. The code detector verifies each wrapper.

import (
	"fmt"
	"strings"
)

// EdgeAuthPath is the repo path of the edge auth file.
const EdgeAuthPath = ".ukar/security-surface/edge-auth.yaml"

// EdgeAuth is the edge auth file of a repo.
type EdgeAuth struct {
	Version  int           `yaml:"version" json:"version"`
	Wrappers []EdgeWrapper `yaml:"wrappers" json:"wrappers"`
}

// EdgeWrapper is one auth function that wraps the router, with the handler packages behind it.
type EdgeWrapper struct {
	FQN             string   `yaml:"fqn" json:"fqn"`
	AppliedIn       string   `yaml:"applied_in" json:"applied_in"`
	Covers          []string `yaml:"covers" json:"covers"`
	ExcludePackages []string `yaml:"exclude_packages" json:"exclude_packages"`
	ExcludeHandlers []string `yaml:"exclude_handlers" json:"exclude_handlers"`
	Reason          string   `yaml:"reason" json:"reason"`
}

// Validate refuses a wrong version, an empty wrapper list and an entry with a missing or empty field.
func (e EdgeAuth) Validate() error {
	if e.Version != GateFileVersion {
		return fmt.Errorf("%w: edge auth version %d, want %d", ErrGateFile, e.Version, GateFileVersion)
	}
	if len(e.Wrappers) == 0 {
		return fmt.Errorf("%w: edge auth has no wrapper", ErrGateFile)
	}
	for i, w := range e.Wrappers {
		if w.FQN == "" || w.AppliedIn == "" || w.Reason == "" || len(w.Covers) == 0 {
			return fmt.Errorf("%w: edge auth wrapper %d needs fqn, applied_in, reason and covers", ErrGateFile, i)
		}
		for _, s := range append(append(append([]string{}, w.Covers...), w.ExcludePackages...), w.ExcludeHandlers...) {
			if strings.TrimSpace(s) == "" {
				return fmt.Errorf("%w: edge auth wrapper %s has an empty package or handler", ErrGateFile, w.FQN)
			}
		}
	}
	return nil
}

// Guards tells if the wrapper is in front of a handler FQN. An exclude wins over covers.
func (w EdgeWrapper) Guards(handler string) bool {
	for _, h := range w.ExcludeHandlers {
		if h == handler {
			return false
		}
	}
	pkg := PackageOf(handler)
	if underAny(pkg, w.ExcludePackages) {
		return false
	}
	return underAny(pkg, w.Covers)
}

// PackageOf gives the package path of a FQN: the text before the first dot after the last slash.
func PackageOf(fqn string) string {
	slash := strings.LastIndex(fqn, "/")
	if dot := strings.Index(fqn[slash+1:], "."); dot >= 0 {
		return fqn[:slash+1+dot]
	}
	return fqn
}

// underAny tells if pkg is one of the prefixes, or under one of them on a whole path segment.
func underAny(pkg string, prefixes []string) bool {
	for _, p := range prefixes {
		if pkg == p || strings.HasPrefix(pkg, p+"/") {
			return true
		}
	}
	return false
}
