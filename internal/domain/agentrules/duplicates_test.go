package agentrules

import (
	"reflect"
	"testing"
)

func layersOf(t *testing.T, pairs ...string) []Layer {
	t.Helper()
	var out []Layer
	for i := 0; i < len(pairs); i += 2 {
		l, err := NewLayer(pairs[i], pairs[i+1])
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, l)
	}
	return out
}

func TestFindDuplicatesSeededSentenceIsFoundWithBothLayers(t *testing.T) {
	ls := layersOf(t,
		"A.md", "Write all agent text in ASD-STE100 English. Other rule that is only here today.",
		"B.md", "Reply in English. Write all agent text in ASD-STE100 English.")
	want := []Duplicate{{Sentence: "write all agent text in asd-ste100 english", Layers: []string{"A.md", "B.md"}}}
	if got := FindDuplicates(ls); !reflect.DeepEqual(got, want) {
		t.Fatalf("duplicates = %v, want %v", got, want)
	}
}

func TestFindDuplicatesIgnoresCaseSpacesAndMarkup(t *testing.T) {
	ls := layersOf(t,
		"A.md", "- **Never** modify code without a card in doing.",
		"B.md", "NEVER   modify code without a `card` in doing")
	if got := FindDuplicates(ls); len(got) != 1 {
		t.Fatalf("duplicates = %v, want 1 (the markup and the case do not hide a copy)", got)
	}
}

func TestFindDuplicatesRepeatInsideOneLayerIsNotADuplicate(t *testing.T) {
	ls := layersOf(t, "A.md", "Write all agent text in English please.\nWrite all agent text in English please.", "B.md", "Something else that has enough words here.")
	if got := FindDuplicates(ls); got != nil {
		t.Fatalf("duplicates = %v, want none", got)
	}
}

func TestFindDuplicatesShortSentenceIsIgnored(t *testing.T) {
	ls := layersOf(t, "A.md", "Use the hook.", "B.md", "Use the hook.")
	if got := FindDuplicates(ls); got != nil {
		t.Fatalf("duplicates = %v, want none for a sentence of 3 words", got)
	}
}

func TestFindDuplicatesThreeLayersListAllNamesInOrder(t *testing.T) {
	s := "Write all agent text in ASD-STE100 English."
	ls := layersOf(t, "C.md", s, "A.md", s, "B.md", s)
	got := FindDuplicates(ls)
	if len(got) != 1 || !reflect.DeepEqual(got[0].Layers, []string{"C.md", "A.md", "B.md"}) {
		t.Fatalf("duplicates = %v, want one with the layers in the given order", got)
	}
}

func TestFindDuplicatesAreSortedBySentence(t *testing.T) {
	ls := layersOf(t,
		"A.md", "Zebra rule that has enough words here.\nAlpha rule that has enough words here.",
		"B.md", "Alpha rule that has enough words here.\nZebra rule that has enough words here.")
	got := FindDuplicates(ls)
	if len(got) != 2 || got[0].Sentence >= got[1].Sentence {
		t.Fatalf("duplicates = %v, want 2 sorted by sentence", got)
	}
}

func TestFindDuplicatesCleanLayersGiveNone(t *testing.T) {
	ls := layersOf(t, "A.md", "First rule that has enough words here.", "B.md", "Second rule that has enough words here.")
	if got := FindDuplicates(ls); got != nil {
		t.Fatalf("duplicates = %v, want none", got)
	}
}
