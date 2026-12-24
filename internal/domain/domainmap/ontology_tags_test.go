package domainmap

import "testing"

func TestScanOntologyTags_NarrowestSpanDocCommentAndFallback(t *testing.T) {
	file := "pkg/order/service.go"
	src := []byte(`package order

// @capability CAP-ORDER Order processing
type OrderService struct{}

// @rule BR-DISCOUNT Cap discount at 20%
func (s *OrderService) ApplyDiscount() {
	// @invariant INV-NONNEG Balance stays non-negative
	// @decision DEC-ROUND Half-even rounding
	return
}

func HelperWithoutEndLine() {} // @rule BR-HELPER Inline helper rule
`)
	entities := []CodeEntity{
		{FQN: "pkg/order", Kind: EntityKindPackage, Name: "order", File: file, Line: 1, EndLine: 14},
		{FQN: "pkg/order.OrderService", Kind: EntityKindStruct, Name: "OrderService", File: file, Line: 4, EndLine: 4},
		{FQN: "pkg/order.OrderService.ApplyDiscount", Kind: EntityKindMethod, Name: "ApplyDiscount", File: file, Line: 7, EndLine: 11},
		{FQN: "pkg/order.HelperWithoutEndLine", Kind: EntityKindFunc, Name: "HelperWithoutEndLine", File: file, Line: 13, EndLine: 0},
	}

	tags := ScanOntologyTags(file, src, entities)
	if len(tags) != 5 {
		t.Fatalf("expected 5 tags, got %d: %+v", len(tags), tags)
	}

	want := map[string]string{
		"CAP-ORDER":   "pkg/order.OrderService",
		"BR-DISCOUNT": "pkg/order.OrderService.ApplyDiscount",
		"INV-NONNEG":  "pkg/order.OrderService.ApplyDiscount",
		"DEC-ROUND":   "pkg/order.OrderService.ApplyDiscount",
		"BR-HELPER":   "pkg/order.HelperWithoutEndLine",
	}
	for _, tag := range tags {
		if want[tag.ID] != tag.EntityFQN {
			t.Errorf("tag %s bound to %q, want %q", tag.ID, tag.EntityFQN, want[tag.ID])
		}
		if tag.Evidence == "" || tag.File != file || tag.Line <= 0 {
			t.Errorf("missing file:line evidence on tag %+v", tag)
		}
	}
}
