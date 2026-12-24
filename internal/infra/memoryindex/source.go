// Package memoryindex holds the adapters of the memoryindex context: the topic files, the index file with its
// backup, and the embeddings. It imports the standard library and the memoryindex domain only.
package memoryindex

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	ds "github.com/samuraisatoshi/ukar/internal/domain/memoryindex"
)

// OpeningChars is the length of the start of the body that the retrieval check uses.
const OpeningChars = 400

// DirSource reads the topic files of a memory folder. It only reads.
type DirSource struct {
	Dir string
}

// Entries reads each .md file of the folder, except the index. A file with no valid frontmatter is an error that names it.
func (s DirSource) Entries(ctx context.Context) ([]ds.Entry, error) {
	items, err := os.ReadDir(s.Dir)
	if err != nil {
		return nil, fmt.Errorf("memoryindex: read the memory folder %s: %w", s.Dir, err)
	}
	var out []ds.Entry
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := it.Name()
		if it.IsDir() || !strings.HasSuffix(name, ".md") || name == ds.IndexFile {
			continue
		}
		if it.Type()&os.ModeSymlink != 0 { // a link could lead to a file outside the folder
			return nil, fmt.Errorf("%w: %s is a symbolic link, and only plain files are read", ds.ErrOutsideProjects, name)
		}
		raw, err := os.ReadFile(filepath.Join(s.Dir, name))
		if err != nil {
			return nil, fmt.Errorf("memoryindex: read %s: %w", name, err)
		}
		e, err := parseTopic(name, string(raw))
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].File() < out[j].File() })
	return out, nil
}

func parseTopic(file, raw string) (ds.Entry, error) {
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return ds.Entry{}, fmt.Errorf("memoryindex: %s has no frontmatter", file)
	}
	front, body, ok := strings.Cut(rest, "\n---")
	if !ok {
		return ds.Entry{}, fmt.Errorf("memoryindex: %s has a frontmatter that is not closed", file)
	}
	var name, desc, typ string
	for _, line := range strings.Split(front, "\n") {
		switch t := strings.TrimSpace(line); {
		case strings.HasPrefix(line, "name:"):
			name = value(t, "name:")
		case strings.HasPrefix(line, "description:"):
			desc = value(t, "description:")
		case strings.HasPrefix(t, "type:"):
			typ = value(t, "type:")
		}
	}
	kind, err := ds.ParseKind(typ)
	if err != nil {
		return ds.Entry{}, fmt.Errorf("memoryindex: %s: %w", file, err)
	}
	e, err := ds.NewEntry(file, name, desc, kind, opening(body))
	if err != nil {
		return ds.Entry{}, fmt.Errorf("memoryindex: %w", err)
	}
	return e, nil
}

func value(line, key string) string {
	return strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, key)), "\"'")
}

func opening(body string) string {
	r := []rune(strings.TrimSpace(body))
	if len(r) > OpeningChars {
		r = r[:OpeningChars]
	}
	return string(r)
}
