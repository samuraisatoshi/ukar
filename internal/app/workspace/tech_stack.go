package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

// defaultTechVocab is the embedded vocabulary. A test proves that it parses, so a parse failure at start is a build fault.
var defaultTechVocab = mustParseTechVocab(ontology.TechVocabYAML)

// ParseTechVocab decodes a vocabulary file, refuses an unknown key, validates it and sets its SHA-256 hash.
func ParseTechVocab(raw []byte) (*workspace.TechVocab, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var v workspace.TechVocab
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("%w: decode: %v", workspace.ErrTechVocabInvalid, err)
	}
	if err := v.Validate(); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	v.Hash = hex.EncodeToString(sum[:])
	return &v, nil
}

func mustParseTechVocab(raw []byte) *workspace.TechVocab {
	v, err := ParseTechVocab(raw)
	if err != nil {
		panic(fmt.Sprintf("workspace: embedded internal/ontology/tech-vocab.yaml: %v", err))
	}
	return v
}

// ReadStack gives the canonical view of the declared stack of a workspace (CD-WORKSPACE-STACK-VOCAB).
// It only reads the workspace record and never writes it.
func (s *WorkspaceService) ReadStack(ctx context.Context, id string) (workspace.StackReading, error) {
	w, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return workspace.StackReading{}, fmt.Errorf("workspace: read stack of %q: %w", id, err)
	}
	if w == nil {
		return workspace.StackReading{}, fmt.Errorf("workspace: read stack of %q: %w", id, workspace.ErrNotFound)
	}
	return defaultTechVocab.Read(w.TechStack, w.DeployTarget), nil
}
