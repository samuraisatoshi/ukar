package dmapp

import (
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

func TestParseSecRoleRulesRefusesBadFiles(t *testing.T) {
	if _, err := DefaultSecRoleRules(); err != nil {
		t.Fatalf("embedded rules: %v", err)
	}
	const fw = "version: 1\nframeworks:\n  - id: a\n    extensions: [.go]\n    imports: ['x']\n    roles: {%s}\n"
	cases := map[string]struct{ raw, want string }{
		"unknown role":  {strings.Replace(fw, "%s", "sql_magic: 'x'", 1), `unknown role "sql_magic"`},
		"bad regex":     {strings.Replace(fw, "%s", "db_access: '('", 1), "rule a/db_access"},
		"no roles":      {strings.Replace(fw, "%s", "", 1), "needs extensions, imports and roles"},
		"unknown key":   {"version: 1\nframeworks: []\nextra: 1\n", "decode"},
		"wrong version": {"version: 2\nframeworks: []\n", "unknown version"},
		"duplicate id": {"version: 1\nframeworks:\n  - {id: a, extensions: [.go], imports: [x], roles: {db_access: x}}\n" +
			"  - {id: a, extensions: [.go], imports: [x], roles: {db_access: x}}\n", "duplicate framework id"},
	}
	for name, c := range cases {
		_, err := ParseSecRoleRules([]byte(c.raw))
		if !errors.Is(err, domainmap.ErrSecRoleRulesInvalid) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want ErrSecRoleRulesInvalid with %q, got %v", name, c.want, err)
		}
	}
}

// TestTagFileNeedsTheImportAndASpan: no import means no tag, and a match with no span is counted, not dropped.
func TestTagFileNeedsTheImportAndASpan(t *testing.T) {
	rules, err := DefaultSecRoleRules()
	if err != nil {
		t.Fatalf("rules: %v", err)
	}
	src := []byte("package p\n\nfunc H(w http.ResponseWriter, r *http.Request) {}\n")
	ents := []domainmap.CodeEntity{{FQN: "p.H", File: "h.go", Line: 3, EndLine: 3}}
	if res := rules.TagFile("h.go", src, ents); len(res.Roles) != 0 {
		t.Errorf("a file with no net/http import must get no tag: %v", res.Roles)
	}
	src = []byte("package p\n\nimport \"net/http\"\n\nfunc H(w http.ResponseWriter, r *http.Request) {}\n")
	ents = []domainmap.CodeEntity{{FQN: "p.H", File: "h.go", Line: 5}}
	res := rules.TagFile("h.go", src, ents)
	if len(res.Roles) != 0 || res.Unplaced != 1 || res.NoSpanEnt != 1 {
		t.Errorf("an entity with no span must give an unplaced match: %+v", res)
	}
}
