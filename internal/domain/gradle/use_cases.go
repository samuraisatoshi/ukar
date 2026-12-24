package gradle

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// Get returns the value of key in the build.gradle at filePath.
func Get(filePath, key string) (GetResult, error) {
	lines, err := readLines(filePath)
	if err != nil {
		return GetResult{}, fmt.Errorf("gradle.get: %w", err)
	}
	prefix := key + " "
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, prefix) || strings.HasPrefix(trimmed, key+"=") {
			val := extractValue(trimmed, key)
			return GetResult{Key: key, Value: val, Found: true, Line: i + 1}, nil
		}
	}
	return GetResult{Key: key, Found: false}, nil
}

// Set updates or appends key = value in the build.gradle at filePath.
func Set(filePath, key, value string) (SetResult, error) {
	lines, err := readLines(filePath)
	if err != nil {
		return SetResult{}, fmt.Errorf("gradle.set: %w", err)
	}

	prefix := key + " "
	newLine := key + " = " + value
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, prefix) || strings.HasPrefix(trimmed, key+"=") {
			old := extractValue(trimmed, key)
			lines[i] = newLine
			if err := writeLines(filePath, lines); err != nil {
				return SetResult{}, fmt.Errorf("gradle.set: %w", err)
			}
			return SetResult{Key: key, OldValue: old, NewValue: value, Line: i + 1}, nil
		}
	}

	lines = append(lines, newLine)
	if err := writeLines(filePath, lines); err != nil {
		return SetResult{}, fmt.Errorf("gradle.set append: %w", err)
	}
	return SetResult{Key: key, NewValue: value, Line: len(lines), Created: true}, nil
}

// Search finds all lines in filePath matching pattern (case-insensitive substring).
func Search(filePath, pattern string) (SearchResult, error) {
	lines, err := readLines(filePath)
	if err != nil {
		return SearchResult{}, fmt.Errorf("gradle.search: %w", err)
	}
	lp := strings.ToLower(pattern)
	var matches []Match
	for i, line := range lines {
		if strings.Contains(strings.ToLower(line), lp) {
			matches = append(matches, Match{Line: i + 1, Content: strings.TrimSpace(line)})
		}
	}
	if matches == nil {
		matches = []Match{}
	}
	return SearchResult{Pattern: pattern, Matches: matches, Count: len(matches)}, nil
}

// ListDeps parses all dependency declarations from the build.gradle at filePath.
func ListDeps(filePath string) (ListDepsResult, error) {
	lines, err := readLines(filePath)
	if err != nil {
		return ListDepsResult{}, fmt.Errorf("gradle.list-deps: %w", err)
	}

	var deps []Dependency
	for _, line := range lines {
		dep, ok := parseDependency(line)
		if ok {
			deps = append(deps, dep)
		}
	}
	if deps == nil {
		deps = []Dependency{}
	}
	return ListDepsResult{FilePath: filePath, Dependencies: deps, Count: len(deps)}, nil
}

// Schema returns the top-level sections and key count of the build.gradle at filePath.
func Schema(filePath string) (SchemaResult, error) {
	lines, err := readLines(filePath)
	if err != nil {
		return SchemaResult{}, fmt.Errorf("gradle.schema: %w", err)
	}

	sectionRe := regexp.MustCompile(`^(\w+)\s*\{`)
	keys := make(map[string]int)
	var sections []string
	seen := map[string]bool{}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if m := sectionRe.FindStringSubmatch(trimmed); m != nil {
			if !seen[m[1]] {
				sections = append(sections, m[1])
				seen[m[1]] = true
			}
			continue
		}
		parts := strings.SplitN(trimmed, "=", 2)
		if len(parts) == 2 {
			k := strings.TrimSpace(parts[0])
			if k != "" && !strings.Contains(k, " ") {
				keys[k]++
			}
		}
	}

	return SchemaResult{FilePath: filePath, Sections: sections, Keys: keys}, nil
}

// ── helpers ───────────────────────────────────────────────────────────

var depRe = regexp.MustCompile(
	`^\s*(\w+)\s*['"]([\w.-]+):([\w.-]+):?([\w.\-]*)['"]\s*$`,
)

func parseDependency(line string) (Dependency, bool) {
	m := depRe.FindStringSubmatch(line)
	if m == nil {
		return Dependency{}, false
	}
	return Dependency{
		Scope:   m[1],
		Group:   m[2],
		Name:    m[3],
		Version: m[4],
		Raw:     strings.TrimSpace(line),
	}, true
}

func extractValue(line, key string) string {
	after := line[len(key):]
	after = strings.TrimLeft(after, " =")
	return strings.Trim(after, `'"`)
}

func readLines(filePath string) ([]string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	return lines, sc.Err()
}

func writeLines(filePath string, lines []string) error {
	return os.WriteFile(filePath, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}
