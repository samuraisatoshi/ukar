package filemanager

import (
	"path/filepath"
	"strings"
)

// blockedPrefixes are key file name prefixes: id_rsa.pub and id_ed25519_sk match too.
var blockedPrefixes = []string{"id_rsa", "id_ed25519", "id_ecdsa"}

// blockedPathParts are path fragments that mark a sensitive file. The order is the order of the checks.
var blockedPathParts = []string{".aws/credentials", ".kube/config", "service-account", ".secrets/"}

// SensitiveRule says whether absPath is a sensitive file and names the rule that says so.
// The rule is a fixed label from the tables above. It never holds a part of absPath.
func SensitiveRule(absPath string) (rule string, blocked bool) {
	if ext := strings.ToLower(filepath.Ext(absPath)); blockedExtensions[ext] {
		return "extension " + ext, true
	}
	base := strings.ToLower(filepath.Base(absPath))
	if blockedNames[base] {
		return "file name " + base, true
	}
	for _, prefix := range blockedPrefixes {
		if strings.HasPrefix(base, prefix) {
			return "file name prefix " + prefix, true
		}
	}
	norm := filepath.ToSlash(absPath)
	for _, part := range blockedPathParts {
		if strings.Contains(norm, part) {
			return "path contains " + part, true
		}
	}
	return "", false
}
