package icg

import "fmt"

// RelationTarget lists the edge targets that decide one relation class: exact types, or classes and each subclass.
type RelationTarget struct {
	Types   []string `yaml:"types" json:"types,omitempty"`
	Classes []string `yaml:"classes" json:"classes,omitempty"`
}

// validateRelationTargets refuses an unknown relation class, type or class, and a type that two relation classes decide.
func (t TBox) validateRelationTargets() error {
	for _, rel := range sortedKeys(t.RelationTargets) {
		if _, ok := t.Relations[rel]; !ok {
			return fmt.Errorf("%w: relation target %q is not a relation class", ErrTBoxInvalid, rel)
		}
		for _, typeID := range t.RelationTargets[rel].Types {
			if _, ok := t.Types[typeID]; !ok {
				return fmt.Errorf("%w: relation target %q names unknown type %q", ErrTBoxInvalid, rel, typeID)
			}
		}
		for _, class := range t.RelationTargets[rel].Classes {
			if !t.KnownClass(class) {
				return fmt.Errorf("%w: relation target %q names unknown class %q", ErrTBoxInvalid, rel, class)
			}
		}
	}
	for _, typeID := range sortedKeys(t.Types) {
		var hits []string
		for _, rel := range sortedKeys(t.RelationTargets) {
			if t.decides(rel, typeID) {
				hits = append(hits, rel)
			}
		}
		if len(hits) > 1 {
			return fmt.Errorf("%w: type %q gets two relation classes %v", ErrTBoxInvalid, typeID, hits)
		}
	}
	return nil
}

// decides tells whether relation class rel decides an edge target of typeID.
func (t TBox) decides(rel, typeID string) bool {
	target := t.RelationTargets[rel]
	for _, id := range target.Types {
		if id == typeID {
			return true
		}
	}
	for _, class := range target.Classes {
		if t.IsA(typeID, class) {
			return true
		}
	}
	return false
}

// EdgeSemantic gives the relation class of an edge of relation type relation to a target of typeID.
// It gives "" when no relation class refines relation or when the target type decides none.
// Validate must pass first: then at most one relation class decides a type.
func (t TBox) EdgeSemantic(relation, targetType string) string {
	for _, rel := range sortedKeys(t.RelationTargets) {
		if t.Relations[rel] == relation && t.decides(rel, targetType) {
			return rel
		}
	}
	return ""
}
