package extractor

// sec_role_tagger.go — reads the files of a scope run and tags them (CD-DOMAINMAP-SECURITY-ROLES).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var _ domainmap.SecRoleTagger = (*FileSecRoleTagger)(nil)

// maxSecRoleFileBytes bounds one read. A larger file is not scanned and is counted in LargeFiles.
const maxSecRoleFileBytes = 8 << 20

var (
	errSecRoleFileTooLarge = errors.New("sec role tagger: file over the read limit")
	errSecRoleOutsideRoot  = errors.New("sec role tagger: file outside the root")
)

// FileSecRoleTagger reads each source file inside the scope root and applies the rules.
type FileSecRoleTagger struct{ rules domainmap.SecRoleRules }

// NewFileSecRoleTagger returns a tagger for rules.
func NewFileSecRoleTagger(rules domainmap.SecRoleRules) *FileSecRoleTagger {
	return &FileSecRoleTagger{rules: rules}
}

// TagScope tags the entities of one scope run. Each read stays inside root (os.Root refuses an escape).
// A file that it cannot read, or that is outside root, is counted and skipped: the analyze does not fail for it.
func (t *FileSecRoleTagger) TagScope(ctx context.Context, root string, entities []domainmap.CodeEntity) (domainmap.SecRoleScopeResult, error) {
	res := domainmap.SecRoleScopeResult{RulesHash: t.rules.Hash()}
	byFile := map[string][]domainmap.CodeEntity{}
	for _, e := range entities {
		if e.File != "" && t.rules.AppliesToPath(e.File) {
			byFile[e.File] = append(byFile[e.File], e)
		}
	}
	if len(byFile) == 0 {
		return res, nil
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return res, fmt.Errorf("sec role tagger: open root %q: %w", root, err)
	}
	defer dir.Close()
	names := make([]string, 0, len(byFile))
	for f := range byFile {
		names = append(names, f)
	}
	sort.Strings(names)
	for _, file := range names {
		if err := ctx.Err(); err != nil {
			return res, fmt.Errorf("sec role tagger: cancelled: %w", err)
		}
		src, err := readInRoot(dir, root, file)
		switch {
		case errors.Is(err, errSecRoleFileTooLarge):
			res.LargeFiles++
			continue
		case errors.Is(err, errSecRoleOutsideRoot):
			res.OutsideRootFiles++
			continue
		case err != nil:
			res.UnreadableFiles++
			continue
		}
		tag := t.rules.TagFile(file, src, byFile[file])
		res.Roles = append(res.Roles, tag.Roles...)
		res.Unplaced += tag.Unplaced
		res.NoSpanEntities += tag.NoSpanEnt
	}
	return res, nil
}

// readInRoot reads file through dir. An absolute path must be under root. A path that leaves root is an error.
func readInRoot(dir *os.Root, root, file string) ([]byte, error) {
	rel := file
	if filepath.IsAbs(file) {
		r, err := filepath.Rel(root, file)
		if err != nil {
			return nil, fmt.Errorf("%w: %q, root %q: %v", errSecRoleOutsideRoot, file, root, err)
		}
		rel = r
	}
	if !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("%w: %q, root %q", errSecRoleOutsideRoot, file, root)
	}
	f, err := dir.Open(rel)
	if err != nil {
		return nil, fmt.Errorf("sec role tagger: open %q: %w", file, err)
	}
	defer f.Close()
	src, err := io.ReadAll(io.LimitReader(f, maxSecRoleFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("sec role tagger: read %q: %w", file, err)
	}
	if len(src) > maxSecRoleFileBytes {
		return nil, fmt.Errorf("%w: %q is larger than %d bytes", errSecRoleFileTooLarge, file, maxSecRoleFileBytes)
	}
	return src, nil
}
