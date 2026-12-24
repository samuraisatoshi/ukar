package dmapp

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// AnalyzeTarget is one (root, mode) combination to analyze, resolved from a
// registered domainmap.DomainRoot (EP-DOMAINMAP-MULTI-ROOT card 5).
type AnalyzeTarget struct {
	Name     string
	Path     string
	Language string
	Mode     domainmap.ExtractMode
}

// ErrNilDomainRootService is returned by ResolveAnalyzeAllTargets when roots
// is nil, instead of panicking on the nil-receiver dereference.
var ErrNilDomainRootService = errors.New("resolve analyze-all targets: DomainRootService is nil")

// ResolveAnalyzeAllTargets lists every DomainRoot registered for workspaceID
// (via DomainRootService, the same app-layer service the HTTP handler
// already holds) and returns the cartesian product with modes (defaulting
// to [ExtractModeSyntax] when modes is empty), deduplicated by
// (Path, Language, Mode) — two differently-named DomainRoots that happen to
// point at the same (path, language) would otherwise be analyzed twice into
// the same scope_key, doing duplicate work and misleading a caller into
// thinking two independent roots exist. It does NOT apply confineRoot and
// does NOT call Analyze — those are HTTP-layer concerns (DIP: this package
// must not import internal/infra). The caller (handler) is responsible for
// confining each target's Path before analyzing it, exactly as it already
// does for a raw root= request, and for validating requested modes before
// calling this function (domainmap.IsValidExtractMode).
func ResolveAnalyzeAllTargets(ctx context.Context, roots *DomainRootService, workspaceID string, modes []domainmap.ExtractMode) ([]AnalyzeTarget, error) {
	if roots == nil {
		return nil, ErrNilDomainRootService
	}
	if len(modes) == 0 {
		modes = []domainmap.ExtractMode{domainmap.ExtractModeSyntax}
	}
	registered, err := roots.ListRoots(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("resolve analyze-all targets: %w", err)
	}

	// Sort by Name first so the report is deterministic regardless of the
	// repo's own listing order (e.g. a map-backed fake, or an unordered SQL
	// result) — otherwise which duplicate root "wins" a dedup collision below
	// would vary between runs.
	sort.Slice(registered, func(i, j int) bool { return registered[i].Name < registered[j].Name })

	type key struct {
		path, language string
		mode           domainmap.ExtractMode
	}
	seen := make(map[key]struct{}, len(registered)*len(modes))
	targets := make([]AnalyzeTarget, 0, len(registered)*len(modes))
	for _, root := range registered {
		for _, mode := range modes {
			k := key{root.Path, root.Language, mode}
			if _, dup := seen[k]; dup {
				continue
			}
			seen[k] = struct{}{}
			targets = append(targets, AnalyzeTarget{
				Name:     root.Name,
				Path:     root.Path,
				Language: root.Language,
				Mode:     mode,
			})
		}
	}
	return targets, nil
}
