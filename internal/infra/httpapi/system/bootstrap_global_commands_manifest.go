package syshttp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// globalCommandsManifestFile records, per synced filename, the sha256 of the
// content UKAR last wrote for it — enough to tell whether a file destDir still
// holds is untouched-since-install (safe to prune when its source disappears)
// or was modified by the user (never pruned).
const globalCommandsManifestFile = ".ukar-global-manifest.json"

type commandManifest map[string]string

func hashContent(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// readCommandManifest loads destDir's manifest. A missing or corrupt manifest
// is treated as empty — this only disables pruning for the current run, it
// never aborts the sync (same as a fresh install with no manifest yet).
func readCommandManifest(destDir string) commandManifest {
	raw, err := os.ReadFile(filepath.Join(destDir, globalCommandsManifestFile))
	if err != nil {
		return commandManifest{}
	}
	var m commandManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return commandManifest{}
	}
	return m
}

// writeCommandManifest persists the manifest atomically (temp file + rename)
// so a crash mid-write can never leave a truncated manifest behind.
func writeCommandManifest(destDir string, m commandManifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	destPath := filepath.Join(destDir, globalCommandsManifestFile)
	tmpPath := destPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpPath, destPath)
}

// pruneStaleCommands removes destDir files that a previous sync installed
// (present in prevManifest) but that are no longer in srcNames, provided
// their content in destDir still matches the hash UKAR last wrote there. A
// file whose content diverged (user edited it) or that was never in the
// manifest (user created it) is left untouched.
func pruneStaleCommands(destDir string, prevManifest commandManifest, srcNames map[string]bool) (removed []string, warnings []string) {
	for name, wantHash := range prevManifest {
		if srcNames[name] {
			continue
		}
		destPath := filepath.Join(destDir, name)
		current, err := os.ReadFile(destPath)
		if err != nil {
			continue // already gone
		}
		if hashContent(current) != wantHash {
			warnings = append(warnings, fmt.Sprintf("global_commands: %s modified since install — not pruned", name))
			continue
		}
		if err := os.Remove(destPath); err != nil {
			warnings = append(warnings, fmt.Sprintf("global_commands: cannot prune %s: %v", destPath, err))
			continue
		}
		removed = append(removed, name)
	}
	return removed, warnings
}
