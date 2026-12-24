package secsurface

import "testing"

func TestMatchGlob(t *testing.T) {
	cases := []struct {
		pat, p string
		want   bool
	}{
		{"go.mod", "go.mod", true},
		{"go.mod", "sub/go.mod", false},
		{"**/go.mod", "go.mod", true},
		{"**/go.mod", "a/b/go.mod", true},
		{"**/AndroidManifest.xml", "app/src/main/AndroidManifest.xml", true},
		{"**/*.sql", "db/migrations/0001_init.sql", true},
		{"**/*.sql", "db/migrations/0001_init.sql.bak", false},
		{"src/**/*.ts", "src/a/b/c.ts", true},
		{"src/**/*.ts", "lib/a.ts", false},
		{"*.json", "firebase.json", true},
		{"*.json", "a/firebase.json", false},
		{"fire?ase.json", "firebase.json", true},
		{"**", "any/path", true},
		{"a/**/b", "a/b", true},
		{"a/**/b", "a/x/y/b", true},
		{"a/**/b", "a/x/y/c", false},
	}
	for _, c := range cases {
		if got := MatchGlob(c.pat, c.p); got != c.want {
			t.Errorf("MatchGlob(%q, %q) = %v, want %v", c.pat, c.p, got, c.want)
		}
	}
	if ValidGlob("[") == nil {
		t.Errorf("a bad pattern must be refused")
	}
}
