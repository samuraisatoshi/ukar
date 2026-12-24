package domainmap

// root_suggest_build.go — turns the raw per-directory scan (root_suggest.go)
// into disjoint, valid RootSuggestions. Split out to keep each file focused
// and under the 550-line limit.

import (
	"path"
	"sort"
	"strings"
)

// manifestDir is a directory holding a project manifest, with its resolved
// language.
type manifestDir struct {
	path        string
	lang        string
	hasTSConfig bool
}

// buildSuggestions applies the detection rules to the scanned directories and
// returns disjoint suggestions ordered by path. Rules (scope doc):
//   - Foreign (non-Go) manifest dirs become roots, except those nested under
//     another foreign manifest dir (the ancestor root already covers them),
//     which keeps the set disjoint.
//   - A Go module dir with no nested foreign root becomes a single Go root.
//   - A Go module dir that CONTAINS a nested foreign root is split: its
//     immediate child directories that hold Go source (outside the foreign
//     subtrees and outside nested Go modules) each become a Go root. This is
//     what turns a repo-root go.mod around nested TS packages into
//     {internal, cmd, ...} instead of the overlapping ".".
func buildSuggestions(dirs map[string]*dirInfo) []RootSuggestion {
	var goModules []string
	var foreign []manifestDir
	goSourceDirs := map[string]bool{}

	for dir, info := range dirs {
		if info.hasGoFile {
			goSourceDirs[dir] = true
		}
		lang, hasTS := classifyManifestDir(info)
		if lang == "" {
			continue
		}
		if lang == LangGo {
			goModules = append(goModules, dir)
		} else {
			foreign = append(foreign, manifestDir{path: dir, lang: lang, hasTSConfig: hasTS})
		}
	}

	foreignRoots := disjointForeignRoots(foreign)
	foreignRootPaths := make([]string, len(foreignRoots))
	for i, f := range foreignRoots {
		foreignRootPaths[i] = f.path
	}

	var out []RootSuggestion
	for _, f := range foreignRoots {
		out = append(out, RootSuggestion{
			Path:       f.path,
			Language:   f.lang,
			Reason:     humanReason(f.lang, f.hasTSConfig),
			Confidence: 0.95,
		})
	}
	out = append(out, goRoots(goModules, goSourceDirs, foreignRootPaths)...)

	out = enforceDisjoint(out)
	assignNames(out)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// disjointForeignRoots drops any foreign manifest dir nested under another
// foreign manifest dir, so monorepo workspace members / packaged dist dirs do
// not overlap their parent package root.
func disjointForeignRoots(foreign []manifestDir) []manifestDir {
	var roots []manifestDir
	for _, f := range foreign {
		nested := false
		for _, other := range foreign {
			if other.path != f.path && isAncestorRel(other.path, f.path) {
				nested = true
				break
			}
		}
		if !nested {
			roots = append(roots, f)
		}
	}
	return roots
}

// goRoots computes the Go roots for every Go module, splitting a module around
// any nested foreign root as described on buildSuggestions.
func goRoots(goModules []string, goSourceDirs map[string]bool, foreignRootPaths []string) []RootSuggestion {
	var out []RootSuggestion
	seen := map[string]bool{}
	for _, g := range goModules {
		// A module nested under another Go module is that outer module's
		// concern only if the outer module isn't split around it; to keep
		// this deterministic and disjoint, each module is processed on its
		// own and the final disjoint guard removes any descendant overlap.
		nestedForeign := false
		for _, fp := range foreignRootPaths {
			if isAncestorRel(g, fp) {
				nestedForeign = true
				break
			}
		}
		if !nestedForeign {
			if !seen[g] {
				seen[g] = true
				out = append(out, RootSuggestion{
					Path: g, Language: LangGo,
					Reason: humanReason(LangGo, false), Confidence: 0.95,
				})
			}
			continue
		}
		// Split: immediate children of g that hold Go source, excluding
		// anything under a foreign root or under a nested Go module.
		for _, child := range goChildrenWithSource(g, goSourceDirs, foreignRootPaths, goModules) {
			if seen[child] {
				continue
			}
			seen[child] = true
			out = append(out, RootSuggestion{
				Path: child, Language: LangGo,
				Reason: "subdiretório Go de " + displayPath(g) + " (módulo dividido ao redor de manifests aninhados)",
				Confidence: 0.9,
			})
		}
	}
	return out
}

// goChildrenWithSource returns the immediate child directories of g (as
// slash paths) that contain Go source somewhere beneath them, excluding Go
// source that belongs to a nested foreign root or a nested Go module.
func goChildrenWithSource(g string, goSourceDirs map[string]bool, foreignRootPaths, goModules []string) []string {
	childSet := map[string]bool{}
	for d := range goSourceDirs {
		if !isAncestorRel(g, d) {
			continue
		}
		if underAny(d, foreignRootPaths) {
			continue
		}
		if underAnyOther(d, g, goModules) {
			continue
		}
		child := firstChildOf(g, d)
		if child == "" {
			continue // Go source loose directly in g; can't root without overlap.
		}
		childSet[child] = true
	}
	children := make([]string, 0, len(childSet))
	for c := range childSet {
		children = append(children, c)
	}
	sort.Strings(children)
	return children
}

// enforceDisjoint greedily keeps suggestions whose Path does not overlap an
// already-kept one (ancestor wins), a defensive backstop for the AddRoot
// overlap rule regardless of how the suggestions were produced.
func enforceDisjoint(in []RootSuggestion) []RootSuggestion {
	sort.SliceStable(in, func(i, j int) bool {
		if len(in[i].Path) != len(in[j].Path) {
			return len(in[i].Path) < len(in[j].Path)
		}
		return in[i].Path < in[j].Path
	})
	var kept []RootSuggestion
	for _, s := range in {
		overlap := false
		for _, k := range kept {
			if s.Path == k.Path || PathsOverlap(absFor(s.Path), absFor(k.Path)) {
				overlap = true
				break
			}
		}
		if !overlap {
			kept = append(kept, s)
		}
	}
	return kept
}

// assignNames fills each suggestion's Name with a unique, valid identifier
// derived from its Path.
func assignNames(sugs []RootSuggestion) {
	used := map[string]bool{}
	for i := range sugs {
		base := slugRootName(sugs[i].Path)
		name := base
		for n := 2; used[name]; n++ {
			name = truncateName(base, maxRootNameLen-3) + "-" + itoa(n)
		}
		used[name] = true
		sugs[i].Name = name
	}
}

// SlugRootName is the exported form of slugRootName, used by the HTTP layer to
// name an AI-advisory "add" suggestion with the same rules the scanner uses.
func SlugRootName(p string) string { return slugRootName(p) }

// slugRootName derives a valid DomainRoot identifier from a slash path.
func slugRootName(p string) string {
	if p == "." || p == "" {
		return "root"
	}
	s := strings.ReplaceAll(p, "/", "-")
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9',
			r == '.' || r == '_' || r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := collapseDashes(b.String())
	out = strings.Trim(out, "-.")
	out = strings.ReplaceAll(out, "..", "-")
	if out == "" {
		return "root"
	}
	return truncateName(out, maxRootNameLen)
}

func collapseDashes(s string) string {
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	return s
}

func truncateName(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return strings.Trim(s[:max], "-.")
}

// --- small path helpers (slash-relative, io/fs convention) ---

// isAncestorRel reports whether anc is a strict ancestor of desc. "." is the
// ancestor of everything except itself.
func isAncestorRel(anc, desc string) bool {
	anc = path.Clean(anc)
	desc = path.Clean(desc)
	if anc == desc {
		return false
	}
	if anc == "." {
		return desc != "."
	}
	return strings.HasPrefix(desc, anc+"/")
}

// firstChildOf returns the immediate child of g on the path to desc (e.g.
// g=".", desc="internal/app" → "internal"; g="a", desc="a/b/c" → "a/b"), or ""
// if desc is not strictly under g.
func firstChildOf(g, desc string) string {
	g = path.Clean(g)
	desc = path.Clean(desc)
	var rel string
	if g == "." {
		rel = desc
	} else if strings.HasPrefix(desc, g+"/") {
		rel = desc[len(g)+1:]
	} else {
		return ""
	}
	seg := rel
	if i := strings.IndexByte(rel, '/'); i >= 0 {
		seg = rel[:i]
	}
	if seg == "" {
		return ""
	}
	if g == "." {
		return seg
	}
	return g + "/" + seg
}

func underAny(d string, roots []string) bool {
	for _, r := range roots {
		if d == path.Clean(r) || isAncestorRel(r, d) {
			return true
		}
	}
	return false
}

func underAnyOther(d, self string, modules []string) bool {
	self = path.Clean(self)
	for _, m := range modules {
		m = path.Clean(m)
		if m == self {
			continue
		}
		// Only a module that is itself nested under self steals source from
		// self's split; an unrelated module elsewhere is irrelevant.
		if isAncestorRel(self, m) && (d == m || isAncestorRel(m, d)) {
			return true
		}
	}
	return false
}

// displayPath renders "." as "raiz" for human reason strings.
func displayPath(p string) string {
	if p == "." || p == "" {
		return "raiz"
	}
	return p
}

// absFor maps a slash-relative suggestion path to a synthetic absolute path so
// PathsOverlap (which cleans/compares absolute paths) can be reused on the
// relative detection paths. The synthetic base is arbitrary and never touches
// the filesystem.
func absFor(p string) string {
	if p == "." || p == "" {
		return "/__ws"
	}
	return "/__ws/" + p
}

// itoa is a tiny int→string to avoid importing strconv for one call site.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
