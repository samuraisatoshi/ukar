package dmapp

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// The ghost-vector purge recognises entity vectors by the domain-level id format,
// so the worker must write exactly that format (12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md).
func TestEmbeddingID_MatchesTheDomainEntityVectorID(t *testing.T) {
	for _, c := range [][2]string{
		{"ws", "pkg.Fn"},
		{"UKAR", "github.com/samuraisatoshi/ukar/internal/x.Y.z"},
		{"a:b", "c:d"},
	} {
		if got, want := embeddingID(c[0], c[1]), domainmap.EntityVectorID(c[0], c[1]); got != want {
			t.Errorf("embeddingID(%q, %q) = %q, want %q", c[0], c[1], got, want)
		}
	}
}
