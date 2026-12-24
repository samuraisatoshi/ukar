package domainmap_test

import (
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

func TestNewDomainRoot_Valid(t *testing.T) {
	r, err := domainmap.NewDomainRoot("ws", "backend-go", "/repo/backend", "go")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.WorkspaceID != "ws" || r.Name != "backend-go" || r.Path != "/repo/backend" || r.Language != "go" {
		t.Errorf("unexpected DomainRoot: %+v", r)
	}
}

func TestNewDomainRoot_LanguageOptional(t *testing.T) {
	r, err := domainmap.NewDomainRoot("ws", "backend-go", "/repo/backend", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.Language != "" {
		t.Errorf("Language must be empty when omitted, got %q", r.Language)
	}
}

func TestNewDomainRoot_EmptyName(t *testing.T) {
	_, err := domainmap.NewDomainRoot("ws", "", "/repo/backend", "")
	if !errors.Is(err, domainmap.ErrEmptyRootName) {
		t.Errorf("expected ErrEmptyRootName, got %v", err)
	}
}

func TestNewDomainRoot_EmptyPath(t *testing.T) {
	_, err := domainmap.NewDomainRoot("ws", "backend-go", "", "")
	if !errors.Is(err, domainmap.ErrEmptyRootPath) {
		t.Errorf("expected ErrEmptyRootPath, got %v", err)
	}
}

// TestNewDomainRoot_RelativePathRejected is the regression test for
// round-2 review Minor #10: a relative Path has no stable meaning outside
// the ukar-core daemon's own working directory at analyze time.
func TestNewDomainRoot_RelativePathRejected(t *testing.T) {
	for _, path := range []string{"repo/backend", "./backend", "../backend"} {
		_, err := domainmap.NewDomainRoot("ws", "backend-go", path, "")
		if !errors.Is(err, domainmap.ErrRelativeRootPath) {
			t.Errorf("path %q: expected ErrRelativeRootPath, got %v", path, err)
		}
	}
}

func TestNewDomainRoot_InvalidNameCharset(t *testing.T) {
	for _, name := range []string{
		"back/end", "back\\end", "..", "back..end", "../escape",
		"back end",    // whitespace
		"back\x00end", // NUL — must be rejected by domain validation, not surface as an opaque pgx error
		"báckend",     // non-ASCII
	} {
		_, err := domainmap.NewDomainRoot("ws", name, "/repo/backend", "")
		if !errors.Is(err, domainmap.ErrInvalidRootName) {
			t.Errorf("name %q: expected ErrInvalidRootName, got %v", name, err)
		}
	}
}

func TestNewDomainRoot_NameTooLong(t *testing.T) {
	long := make([]byte, 129)
	for i := range long {
		long[i] = 'a'
	}
	_, err := domainmap.NewDomainRoot("ws", string(long), "/repo/backend", "")
	if !errors.Is(err, domainmap.ErrInvalidRootName) {
		t.Errorf("129-byte name: expected ErrInvalidRootName, got %v", err)
	}
}

func TestNewDomainRoot_NameAtMaxLength(t *testing.T) {
	max := make([]byte, 128)
	for i := range max {
		max[i] = 'a'
	}
	if _, err := domainmap.NewDomainRoot("ws", string(max), "/repo/backend", ""); err != nil {
		t.Errorf("128-byte name must be accepted, got %v", err)
	}
}

// TestPathsOverlap is the regression test for CD-DOMAINMAP-SCOPE-OVERLAP-
// RESIDUALS resíduo 1: two registered roots whose physical directories nest
// can list the same file across two different scope_keys, and dm_entities
// has no scope_key column to disambiguate a prune DELETE between them.
func TestPathsOverlap(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want bool
	}{
		{"identical paths are not an overlap (deliberately allowed)", "/repo/backend", "/repo/backend", false},
		{"b is a subdirectory of a", "/repo", "/repo/backend", true},
		{"a is a subdirectory of b", "/repo/backend", "/repo", true},
		{"sibling directories do not overlap", "/repo/backend", "/repo/frontend", false},
		{"common string prefix without path separator boundary is not an overlap", "/repo/foo", "/repo/foobar", false},
		{"unrelated absolute paths", "/repo/backend", "/other/place", false},
		{"root and its own root are not an overlap", "/", "/", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := domainmap.PathsOverlap(c.a, c.b); got != c.want {
				t.Errorf("PathsOverlap(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
			}
			// Overlap must be symmetric.
			if got := domainmap.PathsOverlap(c.b, c.a); got != c.want {
				t.Errorf("PathsOverlap(%q, %q) (swapped) = %v, want %v", c.b, c.a, got, c.want)
			}
		})
	}
}
