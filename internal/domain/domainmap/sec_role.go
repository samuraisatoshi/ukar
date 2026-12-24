package domainmap

// sec_role.go — security role tags of code entities (CD-DOMAINMAP-SECURITY-ROLES).
// Rules: obsidian-vault/12-Scope-Docs/CD-DOMAINMAP-SECURITY-ROLES.md.

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// SecRole is a security role of a code entity.
type SecRole string

const (
	SecRoleHTTPHandler    SecRole = "http_handler"
	SecRoleAuthMiddleware SecRole = "auth_middleware"
	SecRoleDBAccess       SecRole = "db_access"
	SecRoleSecretRead     SecRole = "secret_read"
	SecRoleAdminSDKInit   SecRole = "admin_sdk_init"
)

// KnownSecRoles is the closed set of roles.
var KnownSecRoles = map[SecRole]bool{
	SecRoleHTTPHandler: true, SecRoleAuthMiddleware: true, SecRoleDBAccess: true,
	SecRoleSecretRead: true, SecRoleAdminSDKInit: true,
}

// ErrSecRoleRulesInvalid marks a rule file that cannot be used.
var ErrSecRoleRulesInvalid = errors.New("domainmap: invalid security role rules")

// SecRoleFramework is one entry of the rule file, in its raw form.
type SecRoleFramework struct {
	ID         string             `yaml:"id"`
	Extensions []string           `yaml:"extensions"`
	Imports    []string           `yaml:"imports"`
	Roles      map[SecRole]string `yaml:"roles"`
}

// EntityRole is one role of one entity, with the rule that set it and the line that matched first.
type EntityRole struct {
	FQN    string
	Role   SecRole
	RuleID string
	Line   int
}

type compiledRole struct {
	role   SecRole
	ruleID string
	re     *regexp.Regexp
}

type compiledFramework struct {
	id         string
	extensions map[string]bool
	imports    []*regexp.Regexp
	roles      []compiledRole
}

// SecRoleRules is a validated and compiled rule file.
type SecRoleRules struct {
	frameworks []compiledFramework
	hash       string
}

// WithHash gives a copy of the rules that carries the hash of the rule file it came from.
func (r SecRoleRules) WithHash(hash string) SecRoleRules {
	r.hash = hash
	return r
}

// Hash is the hash of the rule file, or "" when the caller did not set one.
func (r SecRoleRules) Hash() string { return r.hash }

// CompileSecRoleRules validates the frameworks and compiles each pattern.
// It refuses an empty or duplicate id, an unknown role, a framework with no import or role, and a bad regex.
func CompileSecRoleRules(frameworks []SecRoleFramework) (SecRoleRules, error) {
	seen := map[string]bool{}
	out := SecRoleRules{}
	for _, f := range frameworks {
		if f.ID == "" || seen[f.ID] {
			return SecRoleRules{}, fmt.Errorf("%w: empty or duplicate framework id %q", ErrSecRoleRulesInvalid, f.ID)
		}
		seen[f.ID] = true
		if len(f.Extensions) == 0 || len(f.Imports) == 0 || len(f.Roles) == 0 {
			return SecRoleRules{}, fmt.Errorf("%w: framework %q needs extensions, imports and roles", ErrSecRoleRulesInvalid, f.ID)
		}
		cf := compiledFramework{id: f.ID, extensions: map[string]bool{}}
		for _, ext := range f.Extensions {
			cf.extensions[strings.ToLower(ext)] = true
		}
		for _, p := range f.Imports {
			re, err := regexp.Compile(p)
			if err != nil {
				return SecRoleRules{}, fmt.Errorf("%w: framework %q import %q: %v", ErrSecRoleRulesInvalid, f.ID, p, err)
			}
			cf.imports = append(cf.imports, re)
		}
		roles := make([]string, 0, len(f.Roles))
		for r := range f.Roles {
			roles = append(roles, string(r))
		}
		sort.Strings(roles)
		for _, r := range roles {
			role := SecRole(r)
			if !KnownSecRoles[role] {
				return SecRoleRules{}, fmt.Errorf("%w: framework %q has unknown role %q", ErrSecRoleRulesInvalid, f.ID, r)
			}
			re, err := regexp.Compile(f.Roles[role])
			if err != nil {
				return SecRoleRules{}, fmt.Errorf("%w: rule %s/%s: %v", ErrSecRoleRulesInvalid, f.ID, r, err)
			}
			cf.roles = append(cf.roles, compiledRole{role: role, ruleID: f.ID + "/" + r, re: re})
		}
		out.frameworks = append(out.frameworks, cf)
	}
	return out, nil
}

// SecRoleTagResult is the tags of one file and the matches that no entity span holds.
// An unplaced match is not a "no role": the extractor gave no span (EndLine 0) for that code.
type SecRoleTagResult struct {
	Roles     []EntityRole
	Unplaced  int
	NoSpanEnt int
}

// TagFile tags the entities of one file. Each match goes to the innermost entity whose span holds its line.
func (r SecRoleRules) TagFile(path string, source []byte, entities []CodeEntity) SecRoleTagResult {
	var res SecRoleTagResult
	var spanned []CodeEntity
	for _, e := range entities {
		if e.File != path {
			continue
		}
		if e.EndLine <= 0 || e.EndLine < e.Line {
			res.NoSpanEnt++
			continue
		}
		spanned = append(spanned, e)
	}
	ext := strings.ToLower(filepath.Ext(path))
	var lines []string
	seen := map[string]int{}
	for _, f := range r.frameworks {
		if !f.extensions[ext] || !f.importedBy(source) {
			continue
		}
		if lines == nil {
			lines = strings.Split(string(source), "\n")
		}
		for _, cr := range f.roles {
			for i, line := range lines {
				if !cr.re.MatchString(line) {
					continue
				}
				owner, ok := innermost(spanned, i+1)
				if !ok {
					res.Unplaced++
					continue
				}
				key := owner.FQN + "|" + cr.ruleID
				if _, dup := seen[key]; dup {
					continue
				}
				seen[key] = len(res.Roles)
				res.Roles = append(res.Roles, EntityRole{FQN: owner.FQN, Role: cr.role, RuleID: cr.ruleID, Line: i + 1})
			}
		}
	}
	sort.Slice(res.Roles, func(a, b int) bool {
		x, y := res.Roles[a], res.Roles[b]
		if x.FQN != y.FQN {
			return x.FQN < y.FQN
		}
		return x.RuleID < y.RuleID
	})
	return res
}

func (f compiledFramework) importedBy(source []byte) bool {
	for _, re := range f.imports {
		if re.Match(source) {
			return true
		}
	}
	return false
}

// innermost gives the entity with the smallest span that holds line. A tie goes to the later start, then the FQN.
func innermost(spanned []CodeEntity, line int) (CodeEntity, bool) {
	var best CodeEntity
	found := false
	for _, e := range spanned {
		if line < e.Line || line > e.EndLine {
			continue
		}
		if !found || narrower(e, best) {
			best, found = e, true
		}
	}
	return best, found
}

func narrower(a, b CodeEntity) bool {
	sa, sb := a.EndLine-a.Line, b.EndLine-b.Line
	if sa != sb {
		return sa < sb
	}
	if a.Line != b.Line {
		return a.Line > b.Line
	}
	return a.FQN < b.FQN
}

// AppliesToPath reports whether a framework rule can apply to a file with this extension.
func (r SecRoleRules) AppliesToPath(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	for _, f := range r.frameworks {
		if f.extensions[ext] {
			return true
		}
	}
	return false
}
