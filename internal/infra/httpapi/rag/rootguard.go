package raghttp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var errRootOutsideBase = errors.New("analyze root outside the allowed base")

// errRootInsideIgnoredDir is wrapped with the specific ignored component that
// matched (e.g. ".ukar"), so callers that want a precise message can extract
// it via errors.As/errors.Unwrap instead of the generic errRootOutsideBase
// message — this is what let a domain root registered at
// <workspace>/.ukar/worktrees/CT-XXX/... pass confinement unnoticed
// (CD-DOMAINMAP-ROOTS-IGNORE-DEFAULT-BYPASS): confineRoot only checked that
// the resolved path stayed inside base, never that no path *component*
// matched domainmap.DefaultIgnoreDirs (the same list the analysis/RAG
// walkers already skip children by — see internal/infra/extractor/regex_base.go
// and internal/infra/httpapi/rag/workspace.go). The walkers can only ever
// skip directories they encounter *during* a walk; they never see the
// ancestor segments of a root that was configured to start already inside
// one, so this check has to live here, at registration time, instead.
type errRootInsideIgnoredDir struct {
	component string
}

func (e *errRootInsideIgnoredDir) Error() string {
	return fmt.Sprintf("analyze root falls inside a default-ignored directory: %q", e.component)
}

func confineRoot(base, root string) (string, error) {
	if base == "" || root == "" {
		return "", errRootOutsideBase
	}
	evalBase, err := canonicalDir(base)
	if err != nil {
		return "", errRootOutsideBase
	}

	candidate := root
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(evalBase, candidate)
	}
	evalRoot, err := canonicalDir(candidate)
	if err != nil {
		return "", errRootOutsideBase
	}

	rel, err := filepath.Rel(evalBase, evalRoot)
	if err != nil || rel == ".." || filepath.IsAbs(rel) ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errRootOutsideBase
	}
	if rel != "." {
		for _, component := range strings.Split(filepath.ToSlash(rel), "/") {
			if domainmap.DefaultIgnoreDirs[component] {
				return "", &errRootInsideIgnoredDir{component: component}
			}
		}
	}
	return evalRoot, nil
}


func canonicalDir(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	eval, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(eval)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errRootOutsideBase
	}
	return eval, nil
}
