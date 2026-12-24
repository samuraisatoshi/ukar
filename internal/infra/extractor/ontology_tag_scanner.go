package extractor

import (
	"context"
	"fmt"
	"os"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var _ domainmap.OntologyTagScanner = (*FileOntologyTagScanner)(nil)

// FileOntologyTagScanner scans analyzed source files inside the workspace root for
// @rule, @invariant, @decision, and @capability ontology annotations.
type FileOntologyTagScanner struct{}

// NewFileOntologyTagScanner constructs a root-confined ontology tag scanner.
func NewFileOntologyTagScanner() *FileOntologyTagScanner {
	return &FileOntologyTagScanner{}
}

// ScanScope reads each unique source file referenced by entities inside root and returns
// deterministic ontology tags anchored to enclosing CodeEntity spans.
func (s *FileOntologyTagScanner) ScanScope(ctx context.Context, root string, entities []domainmap.CodeEntity) ([]domainmap.OntologyTag, error) {
	byFile := make(map[string][]domainmap.CodeEntity)
	for _, e := range entities {
		if e.File != "" {
			byFile[e.File] = append(byFile[e.File], e)
		}
	}
	if len(byFile) == 0 || root == "" {
		return nil, nil
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("ontology tag scanner: open root %q: %w", root, err)
	}
	defer dir.Close()

	files := make([]string, 0, len(byFile))
	for f := range byFile {
		files = append(files, f)
	}
	sort.Strings(files)

	var all []domainmap.OntologyTag
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("ontology tag scanner: cancelled: %w", err)
		}
		src, rerr := readInRoot(dir, root, file)
		if rerr != nil {
			continue
		}
		all = append(all, domainmap.ScanOntologyTags(file, src, byFile[file])...)
	}
	return all, nil
}
