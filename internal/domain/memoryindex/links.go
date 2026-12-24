package memoryindex

import (
	"regexp"
	"sort"
	"strings"
)

// linkTarget matches the target of a link to a .md file of the same folder: no scheme, no folder.
var linkTarget = regexp.MustCompile(`\]\(([^)\s/\\:]+\.md)\)`)

// plainTarget matches a plain line: a bullet, then the name of a .md file of the same folder, then a space or the end of the line.
var plainTarget = regexp.MustCompile(`^\s*[-*]\s+([^\s/\\:()\[\]]+\.md)(?:\s|$)`)

// filesOf gives the files that a line of an index points to: the targets of its links, or else the file name of a plain line.
// Both shapes can be in one index, so a rebuild can read an index that was written in the other shape.
func filesOf(line string) []string {
	var out []string
	for _, m := range linkTarget.FindAllStringSubmatch(line, -1) {
		out = append(out, m[1])
	}
	if len(out) == 0 {
		if m := plainTarget.FindStringSubmatch(line); m != nil {
			out = append(out, m[1])
		}
	}
	return out
}

// Links returns the files that the lines of an index text point to, in link or in plain shape, in order of appearance, without repeats.
func Links(index string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(index, "\n") {
		for _, f := range filesOf(line) {
			if !seen[f] {
				seen[f] = true
				out = append(out, f)
			}
		}
	}
	return out
}

// Coverage compares the topic files with the lines of an index.
type Coverage struct {
	// Missing are the topic files that no line points to.
	Missing []string
	// Broken are the lines that point to no topic file. A line that points to the index itself is not broken.
	Broken []string
}

// Compare gives the topic files that the links miss and the links that point to no topic file. Both lists are sorted.
func Compare(entries []Entry, links []string) Coverage {
	files := map[string]bool{}
	for _, e := range entries {
		files[e.file] = true
	}
	linked := map[string]bool{}
	var c Coverage
	for _, l := range links {
		linked[l] = true
		if !files[l] && l != IndexFile {
			c.Broken = append(c.Broken, l)
		}
	}
	for f := range files {
		if !linked[f] {
			c.Missing = append(c.Missing, f)
		}
	}
	sort.Strings(c.Missing)
	sort.Strings(c.Broken)
	return c
}

// LineOf is the first line of an index text that points to the file, in either shape, or an empty text when no line does.
func LineOf(index, file string) string {
	for _, line := range strings.Split(index, "\n") {
		for _, f := range filesOf(line) {
			if f == file {
				return strings.TrimSpace(line)
			}
		}
	}
	return ""
}
