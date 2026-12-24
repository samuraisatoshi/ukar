package extractor

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// TestLoadConfig_ForcesModMod guards the CD-727 fix: the Go extractor must pass
// -mod=mod to packages.Load so that analyzing a Go repo in vendor mode with a
// stale vendor/modules.txt does not fail with "inconsistent vendoring".
func TestLoadConfig_ForcesModMod(t *testing.T) {
	cfg := loadConfig(context.Background(), "/some/root", domainmap.ExtractModeSyntax)

	if cfg.Dir != "/some/root" {
		t.Fatalf("Dir = %q, want %q", cfg.Dir, "/some/root")
	}
	found := false
	for _, f := range cfg.BuildFlags {
		if f == "-mod=mod" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("BuildFlags = %v, want it to contain %q", cfg.BuildFlags, "-mod=mod")
	}
}
