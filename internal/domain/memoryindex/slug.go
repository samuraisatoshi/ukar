package memoryindex

import "strings"

// MemoryDirName is the folder of the memory files inside the folder of a project.
const MemoryDirName = "memory"

// ArchiveDirName is the folder of the dated backups, next to MemoryDirName.
const ArchiveDirName = "memory-archive"

// ProjectSlug turns the root path of a project into the name that Claude Code gives to its folder in ~/.claude/projects:
// every character that is not an ASCII letter or digit becomes a hyphen. A character outside the Basic Multilingual Plane
// has two UTF-16 units, as in the original rule, so it gives two hyphens.
func ProjectSlug(root string) string {
	var b strings.Builder
	for _, r := range root {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r > 0xFFFF:
			b.WriteString("--")
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}
