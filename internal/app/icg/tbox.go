package icgapp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

// Class finding kinds (CD-ICG-SUBSUMPTION).
const (
	KindUnknownClass = "unknown_class"
	KindClassIgnored = "for_class_ignored"
	KindUnmappedType = "unmapped_type"
)

// defaultTBox is the embedded class hierarchy. A test proves that it parses, so a parse failure at start is a build fault.
var defaultTBox = mustParseTBox(ontology.TBoxYAML)

// ParseTBox decodes a TBox file, refuses an unknown key, validates it and sets its SHA-256 hash.
func ParseTBox(raw []byte) (icg.TBox, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var t icg.TBox
	if err := dec.Decode(&t); err != nil {
		return icg.TBox{}, fmt.Errorf("%w: decode: %v", icg.ErrTBoxInvalid, err)
	}
	if err := t.Validate(); err != nil {
		return icg.TBox{}, err
	}
	sum := sha256.Sum256(raw)
	t.Hash = hex.EncodeToString(sum[:])
	return t, nil
}

func mustParseTBox(raw []byte) icg.TBox {
	t, err := ParseTBox(raw)
	if err != nil {
		panic(fmt.Sprintf("icg: embedded internal/ontology/tbox.yaml: %v", err))
	}
	return t
}

// TBox gives the embedded class hierarchy and its hash, for the secsurf report key.
func (s *Service) TBox() icg.TBox {
	return defaultTBox
}

// appliesTo tells whether a rule reaches an entity of typeID.
// for_type keeps its exact match. for_class adds the match on the class and each subclass.
// With no for_class the result is the same as the old inline for_type check.
func (s ruleSpec) appliesTo(typeID string) bool {
	if s.ForType != "" && typeID != s.ForType {
		return false
	}
	return s.ForClass == "" || defaultTBox.IsA(typeID, s.ForClass)
}

// target names what the rule reaches, for the not-evaluated reason.
func (s ruleSpec) target() string {
	if s.ForClass == "" {
		return noEntitiesReason(s.ForType)
	}
	if s.ForType == "" {
		return fmt.Sprintf("no entities of class %q in env", s.ForClass)
	}
	return fmt.Sprintf("no entities of type %q in class %q in env", s.ForType, s.ForClass)
}

// classIntegrity lists the for_class faults of one rule. The schema_parity check does not read for_class.
func classIntegrity(p icg.Policy, spec ruleSpec) []IntegrityFinding {
	if spec.ForClass == "" {
		return nil
	}
	f := IntegrityFinding{Status: IntegrityStatus, PolicyID: p.ID}
	switch {
	case !defaultTBox.KnownClass(spec.ForClass):
		f.Kind, f.Reason = KindUnknownClass, fmt.Sprintf("class %q is not in the TBox; the rule reaches no entity", spec.ForClass)
	case spec.Check == "schema_parity":
		f.Kind, f.Reason = KindClassIgnored, fmt.Sprintf("check %q does not read for_class %q", spec.Check, spec.ForClass)
	default:
		return nil
	}
	return []IntegrityFinding{f}
}

// unmappedTypes lists each entity type with no class, once per env. It runs only when an active rule uses for_class.
func unmappedTypes(entities []icg.Entity) []IntegrityFinding {
	seen := map[[2]string]bool{}
	var out []IntegrityFinding
	for _, e := range entities {
		key := [2]string{e.TypeID, e.Env}
		if _, ok := defaultTBox.ClassOf(e.TypeID); ok || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, IntegrityFinding{
			Kind: KindUnmappedType, Status: IntegrityStatus, TypeID: e.TypeID, Env: e.Env,
			Reason: fmt.Sprintf("type %q has no class in the TBox; a for_class rule does not reach it", e.TypeID),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TypeID+out[i].Env < out[j].TypeID+out[j].Env })
	return out
}
