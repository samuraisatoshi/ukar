package secsurfaceapp

import (
	"errors"
	"testing"

	workspaceapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

func realStackVocab(t *testing.T) secsurface.StackVocab {
	t.Helper()
	tv, err := workspaceapp.ParseTechVocab(ontology.TechVocabYAML)
	if err != nil {
		t.Fatalf("tech vocab: %v", err)
	}
	tb, err := DefaultTBox()
	if err != nil {
		t.Fatalf("tbox: %v", err)
	}
	v, err := NewStackVocab(tv, tb, ontology.SecSurfaceMarkersYAML)
	if err != nil {
		t.Fatalf("the embedded marker vocabulary must load: %v", err)
	}
	return v
}

// TestRealPacksActivate: the packs of config/security-surface name only known activation values.
func TestRealPacksActivate(t *testing.T) {
	v := realStackVocab(t)
	if len(v.Markers.Hash) != 64 {
		t.Errorf("marker vocabulary hash: %q", v.Markers.Hash)
	}
	if err := secsurface.ValidateActivation(defaultPacks(t).Packs, v); err != nil {
		t.Errorf("real packs: %v", err)
	}
}

func TestMarkerVocabRefusesAnUnknownKey(t *testing.T) {
	known := func(string) bool { return true }
	_, err := ParseMarkerVocab([]byte("version: 1\nmarkers:\n  go: [{glob: go.mod, contain: x}]\n"), known)
	if !errors.Is(err, secsurface.ErrPackInvalid) {
		t.Errorf("a misspelled matcher key must be refused, got %v", err)
	}
}
