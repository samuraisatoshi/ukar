package syshttp

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// globalCommandsSourceDir is the canonical, repo-tracked directory holding
// commands that must be synced into every user's Claude Code home directory.
const globalCommandsSourceDir = ".ukar/commands/global"

// syncGlobalCommands copies every *.md file from srcDir into destDir,
// creating destDir on demand and skipping files whose content already
// matches. Files it previously installed (tracked in destDir's manifest,
// see bootstrap_global_commands_manifest.go) that are no longer in srcDir
// are pruned, provided nobody has edited them since — a file the user
// created or modified is never touched. Returns a per-file status line and
// any non-fatal warnings (e.g. source dir missing).
func syncGlobalCommands(srcDir, destDir string) (detail string, warnings []string) {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return "", []string{fmt.Sprintf("global_commands: source dir unavailable (%s): %v", srcDir, err)}
	}

	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)

	if len(names) == 0 {
		return "no source commands found", nil
	}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", []string{fmt.Sprintf("global_commands: cannot create dest dir (%s): %v", destDir, err)}
	}

	prevManifest := readCommandManifest(destDir)
	newManifest := commandManifest{}
	srcNames := make(map[string]bool, len(names))
	for _, name := range names {
		srcNames[name] = true
	}

	var results []string
	for _, name := range names {
		srcPath := filepath.Join(srcDir, name)
		destPath := filepath.Join(destDir, name)

		srcBytes, err := os.ReadFile(srcPath)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("global_commands: cannot read source %s: %v", srcPath, err))
			continue
		}

		destBytes, err := os.ReadFile(destPath)
		switch {
		case err == nil && bytes.Equal(srcBytes, destBytes):
			results = append(results, fmt.Sprintf("%s: unchanged", name))
			newManifest[name] = hashContent(srcBytes)
			continue
		case err == nil:
			if werr := os.WriteFile(destPath, srcBytes, 0o644); werr != nil {
				warnings = append(warnings, fmt.Sprintf("global_commands: cannot update %s: %v", destPath, werr))
				continue
			}
			results = append(results, fmt.Sprintf("%s: updated", name))
			newManifest[name] = hashContent(srcBytes)
		case os.IsNotExist(err):
			if werr := os.WriteFile(destPath, srcBytes, 0o644); werr != nil {
				warnings = append(warnings, fmt.Sprintf("global_commands: cannot install %s: %v", destPath, werr))
				continue
			}
			results = append(results, fmt.Sprintf("%s: installed", name))
			newManifest[name] = hashContent(srcBytes)
		default:
			warnings = append(warnings, fmt.Sprintf("global_commands: cannot read dest %s: %v", destPath, err))
		}
	}

	removed, pruneWarnings := pruneStaleCommands(destDir, prevManifest, srcNames)
	for _, name := range removed {
		results = append(results, fmt.Sprintf("%s: removed (stale)", name))
	}
	warnings = append(warnings, pruneWarnings...)

	if err := writeCommandManifest(destDir, newManifest); err != nil {
		warnings = append(warnings, fmt.Sprintf("global_commands: cannot write manifest: %v", err))
	}

	return strings.Join(results, "; "), warnings
}

// globalCommandDest names one host's install directory for global commands,
// keyed by a short label used in BootstrapStep.Detail.
type globalCommandDest struct {
	Host string
	Dir  string
}

// globalCommandDestDirs returns every host directory that global commands
// must be synced into, given the user's home directory. Pure function of
// home — kept separate from os.UserHomeDir() so it is unit-testable without
// touching the real filesystem layout.
//
// CD-GRILL-ME-UKAR-GLOBAL-INSTALL: OpenCode reads custom commands from
// ~/.config/opencode/commands/ (its own convention, YAML frontmatter +
// $ARGUMENTS — see opencode.ai/docs/commands), separate from Claude Code's
// ~/.claude/commands/. A command file with a `description` frontmatter block
// works for both hosts, so the same source tree in .ukar/commands/global/ is
// synced into both destinations without any per-host content fork.
func globalCommandDestDirs(home string) []globalCommandDest {
	return []globalCommandDest{
		{Host: "claude", Dir: filepath.Join(home, ".claude", "commands")},
		{Host: "opencode", Dir: filepath.Join(home, ".config", "opencode", "commands")},
	}
}

// ensureGlobalCommands resolves the canonical source dir (relative to the
// repo root, mirroring projectFile's resolution strategy) and every host's
// commands dir, then delegates to syncGlobalCommands for each. Any
// resolution or sync failure is reported as a non-fatal warning — bootstrap
// keeps going regardless.
func ensureGlobalCommands() BootstrapStep {
	srcDir := projectFile(globalCommandsSourceDir)
	if srcDir == "" {
		return BootstrapStep{
			Name:   "global_commands",
			OK:     true,
			Detail: fmt.Sprintf("%s not found — skipped (non-fatal)", globalCommandsSourceDir),
		}
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return BootstrapStep{
			Name:   "global_commands",
			OK:     true,
			Detail: fmt.Sprintf("home directory unavailable — skipped (non-fatal): %v", err),
		}
	}

	var details []string
	var warnings []string
	for _, dest := range globalCommandDestDirs(home) {
		detail, destWarnings := syncGlobalCommands(srcDir, dest.Dir)
		details = append(details, fmt.Sprintf("%s: %s", dest.Host, detail))
		for _, w := range destWarnings {
			warnings = append(warnings, fmt.Sprintf("%s: %s", dest.Host, w))
		}
	}

	if len(warnings) > 0 {
		return BootstrapStep{Name: "global_commands", OK: true, Detail: strings.Join(warnings, "; ")}
	}
	return BootstrapStep{Name: "global_commands", OK: true, Detail: strings.Join(details, " | ")}
}
