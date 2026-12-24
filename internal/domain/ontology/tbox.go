package ontology

import "fmt"

// ClassSpec defines a node or artifact class in the domain ontology TBox.
type ClassSpec struct {
	Parent   string
	Abstract bool
}

// RelationSpec restricts the allowed source (Domain) and target (Range) classes for a relation.
type RelationSpec struct {
	Domain []string
	Range  []string
}

// TBox holds the compiled domain ontology class hierarchy and relation rules.
type TBox struct {
	Version   int
	Hash      string
	Classes   map[string]ClassSpec
	Relations map[RelationKind]RelationSpec
}

// IsSubClassOf reports whether child equals parent or inherits from parent in the TBox hierarchy.
// Walks at most len(Classes) steps so malformed cycles never loop infinitely.
func (t TBox) IsSubClassOf(child, parent string) bool {
	if child == "" || parent == "" {
		return false
	}
	if child == parent {
		_, ok := t.Classes[child]
		return ok
	}
	cur := child
	for step := 0; step <= len(t.Classes); step++ {
		spec, ok := t.Classes[cur]
		if !ok || spec.Parent == "" {
			return false
		}
		if spec.Parent == parent {
			_, parentExists := t.Classes[parent]
			return parentExists
		}
		cur = spec.Parent
	}
	return false
}

// ValidateEdge verifies that rel is declared in the TBox and that fromClass/toClass
// satisfy at least one allowed Domain and Range class via subsumption.
func (t TBox) ValidateEdge(fromClass, toClass string, rel RelationKind) error {
	spec, ok := t.Relations[rel]
	if !ok {
		return fmt.Errorf("%w: relation %q is not defined in TBox", ErrTBoxViolation, rel)
	}
	if !matchesAnyClass(t, fromClass, spec.Domain) {
		return fmt.Errorf("%w: source class %q cannot originate %q", ErrTBoxViolation, fromClass, rel)
	}
	if !matchesAnyClass(t, toClass, spec.Range) {
		return fmt.Errorf("%w: target class %q cannot receive %q", ErrTBoxViolation, toClass, rel)
	}
	return nil
}

func matchesAnyClass(t TBox, actual string, allowed []string) bool {
	for _, parent := range allowed {
		if t.IsSubClassOf(actual, parent) {
			return true
		}
	}
	return false
}
