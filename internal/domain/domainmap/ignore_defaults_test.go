package domainmap

import "testing"

// TestDefaultIgnoreDirs_CoversRealWorkspaceSamples verifies the canonical
// baseline includes directory names confirmed present in a read-only sample
// of real multi-stack workspaces (mobile Flutter/Android/iOS, Node/TS
// backend, Node/TS frontend) that the three previously-diverging hardcoded
// lists did not fully cover (CD-DOMAINMAP-DEFAULT-IGNORE-HARDENING).
func TestDefaultIgnoreDirs_CoversRealWorkspaceSamples(t *testing.T) {
	want := []string{
		// generic build/temp/log artifacts found in real samples
		"bin", "tmp", "cache", "logs", "log", "artifacts", "generated",
		// mobile native build tooling
		".cxx", "Pods", "DerivedData", ".swiftpm", "xcuserdata",
		// python tooling caches
		".pytest_cache", ".ruff_cache",
		// IaC and web-framework build dirs
		".terraform", ".next", ".nuxt", ".turbo", ".expo",
		// previously-covered baseline must still hold
		"node_modules", "vendor", "dist", "build", ".git", ".dart_tool", ".gradle",
	}
	for _, name := range want {
		if !DefaultIgnoreDirs[name] {
			t.Errorf("DefaultIgnoreDirs missing %q", name)
		}
	}
}
