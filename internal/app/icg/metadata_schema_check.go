package icgapp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// schemaKeywords are the metadata schema keywords that SchemaFindings checks or that carry no rule.
var schemaKeywords = map[string]bool{
	"type": true, "required": true, "properties": true,
	"$schema": true, "$id": true, "title": true, "description": true,
}

// propertyKeywords are the keywords of one property that SchemaFindings checks or that carry no rule.
var propertyKeywords = map[string]bool{"type": true, "title": true, "description": true}

type metaSchema struct {
	Type       json.RawMessage            `json:"type"`
	Required   []string                   `json:"required"`
	Properties map[string]json.RawMessage `json:"properties"`
}

// SchemaFindings checks entity metadata against the metadata schema of its type.
// It checks a small subset by hand: type, required and properties.*.type.
// Another keyword gives a metadata_schema_unsupported finding, so nothing passes unchecked.
// It only reports. It never refuses an entity write.
func SchemaFindings(types []icg.EntityType, entities []icg.Entity) []IntegrityFinding {
	byType := map[string][]icg.Entity{}
	for _, ent := range entities {
		byType[ent.TypeID] = append(byType[ent.TypeID], ent)
	}
	var out []IntegrityFinding
	for _, t := range types {
		ents := byType[t.ID]
		if len(ents) == 0 || isEmptySchema(t.MetadataSchema) {
			continue
		}
		schema, unsupported := parseMetaSchema(t.MetadataSchema)
		for _, reason := range unsupported {
			out = append(out, IntegrityFinding{Kind: KindMetadataSchemaUnsupported, Status: IntegrityStatus, TypeID: t.ID, Reason: reason})
		}
		if schema == nil {
			continue
		}
		for _, ent := range ents {
			for _, reason := range schemaMismatches(*schema, ent.Metadata) {
				out = append(out, IntegrityFinding{Kind: KindMetadataSchemaMismatch, Status: IntegrityStatus,
					TypeID: t.ID, EntityID: ent.ID, Env: ent.Env, Reason: reason})
			}
		}
	}
	return out
}

func isEmptySchema(raw json.RawMessage) bool {
	s := string(bytes.TrimSpace(raw))
	return s == "" || s == "{}" || s == "null"
}

// parseMetaSchema returns the checked part of a schema and one reason for each keyword it cannot check.
func parseMetaSchema(raw json.RawMessage) (*metaSchema, []string) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return nil, []string{"metadata schema is not a JSON object: " + err.Error()}
	}
	var reasons []string
	for _, k := range sortedRuleKeys(keys) {
		if !schemaKeywords[k] {
			reasons = append(reasons, fmt.Sprintf("schema keyword %q is not checked", k))
		}
	}
	var s metaSchema
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, append(reasons, "metadata schema has a bad shape: "+err.Error())
	}
	for _, name := range sortedRuleKeys(s.Properties) {
		var prop map[string]json.RawMessage
		if err := json.Unmarshal(s.Properties[name], &prop); err != nil {
			reasons = append(reasons, fmt.Sprintf("property %q is not a JSON object", name))
			continue
		}
		for _, k := range sortedRuleKeys(prop) {
			if !propertyKeywords[k] {
				reasons = append(reasons, fmt.Sprintf("property %q keyword %q is not checked", name, k))
			}
		}
	}
	return &s, reasons
}

// schemaMismatches lists each way the metadata breaks the checked part of the schema.
func schemaMismatches(s metaSchema, metadata json.RawMessage) []string {
	var value any
	if len(bytes.TrimSpace(metadata)) > 0 {
		if err := json.Unmarshal(metadata, &value); err != nil {
			return []string{"metadata is not valid JSON: " + err.Error()}
		}
	}
	var out []string
	if ok, want := typeMatches(s.Type, value); !ok {
		out = append(out, fmt.Sprintf("metadata is %s, schema wants %s", jsonKind(value), want))
	}
	obj, _ := value.(map[string]any)
	for _, name := range s.Required {
		if _, ok := obj[name]; !ok {
			out = append(out, fmt.Sprintf("required key %q is missing", name))
		}
	}
	for _, name := range sortedRuleKeys(s.Properties) {
		v, present := obj[name]
		if !present {
			continue
		}
		var prop struct {
			Type json.RawMessage `json:"type"`
		}
		if err := json.Unmarshal(s.Properties[name], &prop); err != nil {
			continue
		}
		if ok, want := typeMatches(prop.Type, v); !ok {
			out = append(out, fmt.Sprintf("key %q is %s, schema wants %s", name, jsonKind(v), want))
		}
	}
	return out
}

// typeMatches checks a JSON schema "type" value, a string or a list of strings, against a decoded value.
func typeMatches(rawType json.RawMessage, v any) (bool, string) {
	if len(bytes.TrimSpace(rawType)) == 0 {
		return true, ""
	}
	var names []string
	var one string
	if err := json.Unmarshal(rawType, &one); err == nil {
		names = []string{one}
	} else if err := json.Unmarshal(rawType, &names); err != nil {
		return false, "a valid type keyword"
	}
	kind := jsonKind(v)
	for _, n := range names {
		if n == kind || (n == "number" && kind == "integer") {
			return true, ""
		}
	}
	sort.Strings(names)
	return false, strings.Join(names, " or ")
}

func jsonKind(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case float64:
		if x == float64(int64(x)) {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return "unknown"
	}
}
