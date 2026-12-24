package filemanager

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// blockedExtensions are file types that must never be read (security).
var blockedExtensions = map[string]bool{
	".env": true, ".pem": true, ".key": true, ".p12": true,
	".pfx": true, ".jks": true, ".keystore": true, ".der": true,
	".crt": true, ".cer": true, ".csr": true, ".db": true, ".sqlite": true,
}

// blockedNames are specific filenames that must never be read.
var blockedNames = map[string]bool{
	".npmrc": true, ".pypirc": true, ".netrc": true, "credentials": true,
	"id_rsa": true, "id_ecdsa": true, "id_ed25519": true,
}

// isBlocked returns true if the path refers to a sensitive file.
func isBlocked(absPath string) bool {
	_, blocked := SensitiveRule(absPath)
	return blocked
}

// outlineMinLines and outlineMinHeadings gate consultive-mode: below either
// threshold a plain paginated dump is already cheap enough that an outline
// round-trip would cost more tokens than it saves.
const (
	outlineMinLines    = 80
	outlineMinHeadings = 2
)

var outlineHeadingRe = regexp.MustCompile(`^(#{1,6})\s+(.+)`)

// buildOutline extracts every Markdown heading with its line range (end line
// is the line before the next same-or-higher-level heading, or EOF).
func buildOutline(lines []string) []OutlineEntry {
	var out []OutlineEntry
	for i, line := range lines {
		m := outlineHeadingRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		out = append(out, OutlineEntry{Level: len(m[1]), Heading: strings.TrimSpace(m[2]), StartLine: i + 1})
	}
	for idx := range out {
		end := len(lines)
		for j := idx + 1; j < len(out); j++ {
			if out[j].Level <= out[idx].Level {
				end = out[j].StartLine - 1
				break
			}
		}
		out[idx].EndLine = end
	}
	return out
}

// ReadFile returns paginated, line-numbered file content. Consultive mode
// (CD-FILE-READ-CONSULTIVE-OUTLINE): when the caller omits both offset and
// limit on a large enough .md file, it returns a heading outline instead of
// defaulting to the first 200 lines — the caller must then pick a section via
// ReadSection or request an explicit line range.
func ReadFile(absPath string, offset, limit int) (FileReadResult, error) {
	if isBlocked(absPath) {
		return FileReadResult{}, fmt.Errorf("reading '%s' is blocked: sensitive file type", filepath.Base(absPath))
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return FileReadResult{}, fmt.Errorf("file not found: %s", absPath)
	}
	lines := strings.Split(string(data), "\n")
	total := len(lines)

	if offset < 1 && limit < 1 && strings.EqualFold(filepath.Ext(absPath), ".md") && total > outlineMinLines {
		if outline := buildOutline(lines); len(outline) >= outlineMinHeadings {
			return FileReadResult{
				Path:       absPath,
				TotalLines: total,
				IsOutline:  true,
				Outline:    outline,
				Hint: fmt.Sprintf(
					"%d linhas, %d seções — chame file_read-section com um dos headings acima, ou file_read com offset/limit para uma faixa específica.",
					total, len(outline)),
			}, nil
		}
	}

	if offset < 1 {
		offset = 1
	}
	if limit < 1 {
		limit = 200
	}
	startIdx := offset - 1
	if startIdx >= total {
		startIdx = total - 1
	}
	endIdx := startIdx + limit
	if endIdx > total {
		endIdx = total
	}
	slice := lines[startIdx:endIdx]
	var sb strings.Builder
	for i, line := range slice {
		fmt.Fprintf(&sb, "%d: %s\n", startIdx+i+1, line)
	}
	return FileReadResult{
		Path:          absPath,
		TotalLines:    total,
		ReturnedLines: len(slice),
		Offset:        offset,
		Limit:         limit,
		HasMore:       endIdx < total,
		Content:       strings.TrimSuffix(sb.String(), "\n"),
	}, nil
}

// ReadSection extracts content under a Markdown heading (case-insensitive).
func ReadSection(absPath, heading string) (FileReadSectionResult, error) {
	if !strings.HasSuffix(absPath, ".md") {
		return FileReadSectionResult{}, fmt.Errorf("file-read-section only supports .md files")
	}
	if isBlocked(absPath) {
		return FileReadSectionResult{}, fmt.Errorf("reading '%s' is blocked", filepath.Base(absPath))
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return FileReadSectionResult{}, fmt.Errorf("file not found: %s", absPath)
	}
	return sectionFromLines(absPath, heading, strings.Split(string(data), "\n"))
}

// sectionFromLines extracts the section under heading from already-read lines.
func sectionFromLines(absPath, heading string, lines []string) (FileReadSectionResult, error) {
	target := strings.ToLower(strings.TrimLeft(heading, "# "))
	headingRe := outlineHeadingRe

	headingLine, headingLevel := -1, 0
	for i, line := range lines {
		m := headingRe.FindStringSubmatch(line)
		if m != nil && strings.ToLower(strings.TrimSpace(m[2])) == target {
			headingLine = i
			headingLevel = len(m[1])
			break
		}
	}
	if headingLine == -1 {
		return FileReadSectionResult{}, fmt.Errorf("heading '%s' not found in %s", heading, absPath)
	}

	section := []string{lines[headingLine]}
	endLine := headingLine + 1
	for endLine < len(lines) {
		m := headingRe.FindStringSubmatch(lines[endLine])
		if m != nil && len(m[1]) <= headingLevel {
			break
		}
		section = append(section, lines[endLine])
		endLine++
	}
	return FileReadSectionResult{
		Path:      absPath,
		Heading:   heading,
		Content:   strings.Join(section, "\n"),
		StartLine: headingLine + 1,
		EndLine:   endLine,
	}, nil
}

// SearchInFile finds all regex matches with surrounding context lines.
func SearchInFile(absPath, pattern string, contextLines int) (FileSearchResult, error) {
	res, _, err := SearchInFileHashed(absPath, pattern, contextLines)
	return res, err
}

// SearchInFileHashed is SearchInFile plus the ContentHash of the same bytes.
func SearchInFileHashed(absPath, pattern string, contextLines int) (FileSearchResult, string, error) {
	if isBlocked(absPath) {
		return FileSearchResult{}, "", fmt.Errorf("reading '%s' is blocked", filepath.Base(absPath))
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return FileSearchResult{}, "", fmt.Errorf("file not found: %s", absPath)
	}
	return searchLines(absPath, pattern, contextLines, strings.Split(string(data), "\n")), ContentHash(data), nil
}

func searchLines(absPath, pattern string, contextLines int, lines []string) FileSearchResult {
	if contextLines < 0 {
		contextLines = 3
	}

	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		escaped := regexp.QuoteMeta(pattern)
		re = regexp.MustCompile("(?i)" + escaped)
	}

	var matches []FileSearchMatch
	for i, line := range lines {
		if re.MatchString(line) {
			start := i - contextLines
			if start < 0 {
				start = 0
			}
			end := i + contextLines
			if end >= len(lines) {
				end = len(lines) - 1
			}
			ctx := make([]string, 0, end-start+1)
			for j := start; j <= end; j++ {
				ctx = append(ctx, fmt.Sprintf("%d: %s", j+1, lines[j]))
			}
			matches = append(matches, FileSearchMatch{
				LineNumber: i + 1,
				Line:       line,
				Context:    ctx,
			})
		}
	}
	return FileSearchResult{
		Path:       absPath,
		Pattern:    pattern,
		MatchCount: len(matches),
		Matches:    matches,
	}
}

// GetFileInfo returns metadata about a file without reading its content.
func GetFileInfo(absPath string) (FileInfoResult, error) {
	ext := strings.ToLower(filepath.Ext(absPath))
	stat, err := os.Stat(absPath)
	if err != nil {
		return FileInfoResult{Path: absPath, Exists: false, Extension: ext}, nil
	}
	if stat.IsDir() {
		return FileInfoResult{
			Path: absPath, Exists: true, Extension: "",
			SizeBytes: stat.Size(), IsDirectory: true,
		}, nil
	}
	lines := 0
	if stat.Size() < 10*1024*1024 {
		data, rerr := os.ReadFile(absPath)
		if rerr == nil {
			lines = strings.Count(string(data), "\n") + 1
		}
	}
	return FileInfoResult{
		Path:      absPath,
		Exists:    true,
		Extension: ext,
		SizeBytes: stat.Size(),
		Lines:     lines,
	}, nil
}
