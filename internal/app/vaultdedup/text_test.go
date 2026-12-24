package vaultdedup

import "testing"

func TestNormalizeSection_CollapsesWhitespaceAndCase(t *testing.T) {
	got := normalizeSection("  Objetivo do  Card\n\ncom   espaços  \t ")
	want := "objetivo do card com espaços"
	if got != want {
		t.Fatalf("normalizeSection() = %q, want %q", got, want)
	}
}

func TestContainment_IdenticalNormalizedText_ReturnsOne(t *testing.T) {
	a := "Objetivo: reduzir duplicatas no vault."
	b := "objetivo:   reduzir duplicatas no vault.\n"
	if got := containment(a, b); got != 1.0 {
		t.Fatalf("containment() = %v, want 1.0", got)
	}
}

func TestContainment_DisjointText_ReturnsZero(t *testing.T) {
	a := "alfa beta gama"
	b := "delta epsilon zeta"
	if got := containment(a, b); got != 0.0 {
		t.Fatalf("containment() = %v, want 0.0", got)
	}
}

func TestContainment_SmallerFullySubsetOfLarger_ReturnsOne(t *testing.T) {
	small := "card scope objetivo"
	big := "card scope objetivo mais detalhes adicionais que o outro documento nao tem"
	if got := containment(small, big); got != 1.0 {
		t.Fatalf("containment(small, big) = %v, want 1.0", got)
	}
	if got := containment(big, small); got != 1.0 {
		t.Fatalf("containment(big, small) = %v, want 1.0 (symmetric on the min-set)", got)
	}
}

func TestContainment_EmptyEitherSide_ReturnsZero(t *testing.T) {
	if got := containment("", "algo"); got != 0.0 {
		t.Fatalf("containment('', x) = %v, want 0.0", got)
	}
	if got := containment("algo", ""); got != 0.0 {
		t.Fatalf("containment(x, '') = %v, want 0.0", got)
	}
}

func TestContainment_PartialOverlap(t *testing.T) {
	// 3 of 4 tokens in "a" also appear in "b" -> 0.75
	a := "um dois tres quatro"
	b := "um dois tres cinco seis"
	if got := containment(a, b); got != 0.75 {
		t.Fatalf("containment() = %v, want 0.75", got)
	}
}
