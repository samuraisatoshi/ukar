package secsurfaceapp

// stack_vocab.go — the closed sets of pack activation and the marker vocabulary (CD-SECSURF-STACK-RESOLVER).

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// ParseMarkerVocab decodes the marker vocabulary with unknown keys refused, validates it and hashes it.
func ParseMarkerVocab(raw []byte, knownTech func(string) bool) (secsurface.MarkerVocab, error) {
	var v secsurface.MarkerVocab
	if err := decodeStrict(raw, &v); err != nil {
		return secsurface.MarkerVocab{}, fmt.Errorf("%w: marker vocabulary: decode: %v", secsurface.ErrPackInvalid, err)
	}
	if err := v.Validate(knownTech); err != nil {
		return secsurface.MarkerVocab{}, err
	}
	sum := sha256.Sum256(raw)
	v.Hash = hex.EncodeToString(sum[:])
	return v, nil
}

// NewStackVocab builds the activation sets from the tech vocabulary and the TBox.
func NewStackVocab(tv *workspace.TechVocab, tb icg.TBox, markers []byte) (secsurface.StackVocab, error) {
	if tv == nil {
		return secsurface.StackVocab{}, fmt.Errorf("%w: stack vocabulary: no tech vocabulary", secsurface.ErrPackInvalid)
	}
	knownTech := func(id string) bool { _, ok := tv.Techs[id]; return ok }
	platforms := map[string]bool{}
	for _, p := range tv.Platforms {
		platforms[p] = true
	}
	mv, err := ParseMarkerVocab(markers, knownTech)
	if err != nil {
		return secsurface.StackVocab{}, err
	}
	return secsurface.StackVocab{
		Tech:     knownTech,
		Platform: func(p string) bool { return platforms[p] },
		ICGType:  func(t string) bool { _, ok := tb.ClassOf(t); return ok },
		Markers:  mv,
	}, nil
}
