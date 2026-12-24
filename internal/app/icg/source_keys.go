package icgapp

import (
	"bytes"
	"fmt"
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

// Sources of a resource name outside ICG (CD-ICG-ENTITY-IDENTITY).
const (
	KeySourceIbom          = "ibom"
	KeySourceEventWorkflow = "eventworkflow"
	KeySourceManifest      = "manifest"
	KeySourceTerraform     = "terraform"
)

// KeyNoType is the reason when a source kind maps to no ICG type.
const KeyNoType = "no_type"

// KeyNoName is the reason when a Terraform block has no literal name attribute.
const KeyNoName = "no_name"

// SourceTypes maps the resource kinds of each source to an ICG type.
type SourceTypes struct {
	Version int                          `yaml:"version"`
	Sources map[string]map[string]string `yaml:"sources"`
	// TerraformNameAttrs gives the attribute that holds the name of a tf_type. The default is name.
	TerraformNameAttrs map[string]string `yaml:"terraform_name_attrs"`
}

var defaultSourceTypes = mustParseSourceTypes(ontology.SourceTypesYAML, defaultTBox)

// ParseSourceTypes decodes the map, refuses an unknown key or source, and refuses a type that tb does not know.
func ParseSourceTypes(raw []byte, tb icg.TBox) (SourceTypes, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var s SourceTypes
	if err := dec.Decode(&s); err != nil {
		return SourceTypes{}, fmt.Errorf("%w: source types: decode: %v", icg.ErrTBoxInvalid, err)
	}
	known := map[string]bool{KeySourceIbom: true, KeySourceEventWorkflow: true, KeySourceManifest: true, KeySourceTerraform: true}
	sources := make([]string, 0, len(s.Sources))
	for src := range s.Sources {
		sources = append(sources, src)
	}
	sort.Strings(sources)
	for _, src := range sources {
		if !known[src] {
			return SourceTypes{}, fmt.Errorf("%w: source types: unknown source %q", icg.ErrTBoxInvalid, src)
		}
		for kind, typeID := range s.Sources[src] {
			if _, ok := tb.Types[typeID]; !ok {
				return SourceTypes{}, fmt.Errorf("%w: source %q kind %q maps to unknown type %q", icg.ErrTBoxInvalid, src, kind, typeID)
			}
		}
	}
	for tfType := range s.TerraformNameAttrs {
		if _, ok := s.Sources[KeySourceTerraform][tfType]; !ok {
			return SourceTypes{}, fmt.Errorf("%w: source types: terraform_name_attrs names unmapped tf_type %q", icg.ErrTBoxInvalid, tfType)
		}
	}
	return s, nil
}

func mustParseSourceTypes(raw []byte, tb icg.TBox) SourceTypes {
	s, err := ParseSourceTypes(raw, tb)
	if err != nil {
		panic(fmt.Sprintf("icg: embedded internal/ontology/source-types.yaml: %v", err))
	}
	return s
}

// SourceResourceKey gives the canonical key of a resource that a model outside ICG names.
// scope is the account scope that the caller knows for the env, or "" when it is unknown.
// It uses the same rule as EntityResourceKey, so a match with an ICG entity means one real resource.
func SourceResourceKey(source, kind, name, scope string) (string, string) {
	typeID, ok := defaultSourceTypes.Sources[source][kind]
	if !ok {
		return "", KeyNoType
	}
	return defaultTBox.ResourceKey(icg.KeyInput{TypeID: typeID, Name: name, Scope: scope})
}

// TerraformResourceKey gives the key of a Terraform resource block from its domain map metadata.
// Name and project come only from literal tf_attr_* keys. Rules: obsidian-vault/12-Scope-Docs/CD-ICG-ENTITY-IDENTITY.md.
func TerraformResourceKey(meta map[string]string, scope string) (string, string) {
	tfType := meta["tf_type"]
	attr := defaultSourceTypes.TerraformNameAttrs[tfType]
	if attr == "" {
		attr = "name"
	}
	if p := meta["tf_attr_project"]; p != "" {
		scope = p
	}
	name := meta["tf_attr_"+attr]
	if name == "" {
		if _, ok := defaultSourceTypes.Sources[KeySourceTerraform][tfType]; !ok {
			return "", KeyNoType
		}
		return "", KeyNoName
	}
	return SourceResourceKey(KeySourceTerraform, tfType, name, scope)
}
