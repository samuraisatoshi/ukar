package icg

import (
	"errors"
	"fmt"
	"sort"
)

// ErrTBoxInvalid is the cause of each TBox validation error.
var ErrTBoxInvalid = errors.New("icg: invalid tbox")

// TBox is the class hierarchy over the ICG entity types (CD-ICG-SUBSUMPTION).
// It is an overlay: it never changes an EntityType, a RelationType or a policy verdict.
type TBox struct {
	Version int                  `yaml:"version" json:"version"`
	Classes map[string]TBoxClass `yaml:"classes" json:"classes"`
	Types   map[string]string    `yaml:"types" json:"types"`
	// Providers lists the types of each provider (CD-ICG-ENTITY-IDENTITY). Each type has exactly one provider.
	Providers map[string][]string `yaml:"providers" json:"providers"`
	Relations map[string]string   `yaml:"relations" json:"relations"`
	// RelationTargets maps a relation class to the edge targets that decide it (CD-ICG-RELATION-REFINE).
	RelationTargets map[string]RelationTarget `yaml:"relation_targets" json:"relation_targets"`
	Severity        map[string]string         `yaml:"severity" json:"severity"`
	// Hash is the SHA-256 of the source file. The loader sets it.
	Hash string `yaml:"-" json:"hash"`
}

// TBoxClass is one class. An empty Parent marks a root class.
type TBoxClass struct {
	Parent   string `yaml:"parent" json:"parent,omitempty"`
	Abstract bool   `yaml:"abstract" json:"abstract"`
}

// reportSeverities are the severities that the secsurf report accepts.
var reportSeverities = map[string]bool{"critical": true, "high": true, "medium": true, "low": true}

// Validate refuses an unknown parent, a cycle, a type mapped to an unknown class and a bad severity map.
func (t TBox) Validate() error {
	if t.Version < 1 {
		return fmt.Errorf("%w: version %d must be 1 or more", ErrTBoxInvalid, t.Version)
	}
	if len(t.Classes) == 0 {
		return fmt.Errorf("%w: no classes", ErrTBoxInvalid)
	}
	for _, id := range sortedKeys(t.Classes) {
		if p := t.Classes[id].Parent; p != "" {
			if _, ok := t.Classes[p]; !ok {
				return fmt.Errorf("%w: class %q has unknown parent %q", ErrTBoxInvalid, id, p)
			}
		}
		if err := t.checkNoCycle(id); err != nil {
			return err
		}
	}
	for _, typeID := range sortedKeys(t.Types) {
		if _, ok := t.Classes[t.Types[typeID]]; !ok {
			return fmt.Errorf("%w: type %q maps to unknown class %q", ErrTBoxInvalid, typeID, t.Types[typeID])
		}
	}
	for _, id := range sortedKeys(t.Relations) {
		if t.Relations[id] == "" {
			return fmt.Errorf("%w: relation class %q has no parent relation", ErrTBoxInvalid, id)
		}
	}
	if err := t.validateProviders(); err != nil {
		return err
	}
	if err := t.validateRelationTargets(); err != nil {
		return err
	}
	for _, sev := range sortedKeys(t.Severity) {
		if !reportSeverities[t.Severity[sev]] {
			return fmt.Errorf("%w: severity %q maps to unknown report severity %q", ErrTBoxInvalid, sev, t.Severity[sev])
		}
	}
	return nil
}

// checkNoCycle walks the parents of class id. A walk longer than the class count is a cycle.
func (t TBox) checkNoCycle(id string) error {
	seen := map[string]bool{}
	for c := id; c != ""; c = t.Classes[c].Parent {
		if seen[c] {
			return fmt.Errorf("%w: subclass cycle through class %q", ErrTBoxInvalid, c)
		}
		seen[c] = true
	}
	return nil
}

// KnownClass tells whether class is in the hierarchy.
func (t TBox) KnownClass(class string) bool {
	_, ok := t.Classes[class]
	return ok
}

// ClassOf gives the direct class of typeID, or false for an unmapped type.
func (t TBox) ClassOf(typeID string) (string, bool) {
	c, ok := t.Types[typeID]
	return c, ok
}

// IsA tells whether typeID is in class or in a subclass of class. An unmapped type is in no class.
// Validate must pass first: IsA does not guard against a cycle.
func (t TBox) IsA(typeID, class string) bool {
	for c := t.Types[typeID]; c != ""; c = t.Classes[c].Parent {
		if c == class {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
