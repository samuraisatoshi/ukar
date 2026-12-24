package catalog_test

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/mcppolicy"
	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

func TestCatalogPolicyParity(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if len(cat.HotParamTools) != len(mcppolicy.HotParamTools) {
		t.Fatalf("hot_param_tools count = %d, domain = %d", len(cat.HotParamTools), len(mcppolicy.HotParamTools))
	}
	for _, name := range cat.HotParamTools {
		if !mcppolicy.HotParamTools[name] {
			t.Fatalf("catalog hot param tool %q missing from domain mcppolicy.HotParamTools", name)
		}
	}
	for name := range cat.Tools {
		if cls := mcppolicy.ClassifyOrEmpty(name); cls == "" {
			t.Errorf("unclassified catalog tool %q", name)
		}
	}
}
