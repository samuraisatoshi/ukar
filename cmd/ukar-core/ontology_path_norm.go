package main

import (
	"context"
	"path"
	"path/filepath"
	"strings"
)

func resolveWorkspaceRoots(ctx context.Context, wsRepo workspaceRootReader, ws string) []string {
	if wsRepo == nil || strings.TrimSpace(ws) == "" {
		return nil
	}
	w, err := wsRepo.FindByID(ctx, ws)
	if err != nil || w == nil {
		return nil
	}
	seen := make(map[string]struct{}, 4)
	var roots []string
	add := func(raw string) {
		r := strings.TrimSpace(raw)
		if r == "" {
			return
		}
		if _, dup := seen[r]; !dup {
			seen[r] = struct{}{}
			roots = append(roots, r)
		}
		if resolved, err := filepath.EvalSymlinks(r); err == nil {
			resolved = strings.TrimSpace(resolved)
			if resolved != "" {
				if _, dup := seen[resolved]; !dup {
					seen[resolved] = struct{}{}
					roots = append(roots, resolved)
				}
			}
		}
	}
	add(w.GitRoot)
	add(w.Directory)
	return roots
}

func normalizeWorkspaceRelPathAny(roots []string, file string) string {
	if len(roots) == 0 {
		return normalizeWorkspaceRelPath("", file)
	}
	for _, root := range roots {
		if rel := normalizeWorkspaceRelPath(root, file); rel != "" {
			return rel
		}
	}
	if alt := evalSymlinkBestEffort(file); alt != "" && alt != file {
		for _, root := range roots {
			if rel := normalizeWorkspaceRelPath(root, alt); rel != "" {
				return rel
			}
		}
	}
	return ""
}

func evalSymlinkBestEffort(file string) string {
	if !isAbsoluteOrDrive(cleanSlashPath(file)) {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(file); err == nil {
		return resolved
	}
	dir := filepath.Dir(file)
	if dir == "" || dir == "." || dir == file {
		return ""
	}
	if resolvedDir, err := filepath.EvalSymlinks(dir); err == nil {
		return filepath.Join(resolvedDir, filepath.Base(file))
	}
	return ""
}

func normalizeWorkspaceRelPath(workspaceRoot, file string) string {
	candidate := cleanSlashPath(file)
	if candidate == "" || candidate == "." {
		return ""
	}
	root := cleanSlashPath(workspaceRoot)
	if root != "" {
		trimmedRoot := strings.TrimRight(root, "/")
		if trimmedRoot != "" {
			if pathsEqualForPrefix(candidate, trimmedRoot) {
				return ""
			}
			if hasPathPrefix(candidate, trimmedRoot) {
				candidate = candidate[len(trimmedRoot)+1:]
			} else if isAbsoluteOrDrive(candidate) {
				return ""
			}
		}
	}
	rel := cleanSlashPath(candidate)
	rel = strings.TrimPrefix(rel, "./")
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || isAbsoluteOrDrive(rel) {
		return ""
	}
	return rel
}

func cleanSlashPath(raw string) string {
	s := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if s == "" {
		return ""
	}
	isUNC := strings.HasPrefix(s, "//")
	cleaned := path.Clean(s)
	if isUNC && !strings.HasPrefix(cleaned, "//") {
		cleaned = "/" + cleaned
	}
	return cleaned
}

func isAbsoluteOrDrive(p string) bool {
	if strings.HasPrefix(p, "/") {
		return true
	}
	return len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':'
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func hasWindowsDrive(p string) bool {
	return len(p) >= 3 && isASCIIAlpha(p[0]) && p[1] == ':' && p[2] == '/'
}

func normalizeDriveCase(file, root string) (string, string) {
	if hasWindowsDrive(file) && hasWindowsDrive(root) {
		return strings.ToLower(file[:1]) + file[1:], strings.ToLower(root[:1]) + root[1:]
	}
	return file, root
}

func pathsEqualForPrefix(file, root string) bool {
	f, r := normalizeDriveCase(file, root)
	return f == r
}

func hasPathPrefix(file, root string) bool {
	f, r := normalizeDriveCase(file, root)
	return strings.HasPrefix(f, r+"/")
}
