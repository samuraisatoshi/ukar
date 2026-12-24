package fileformat

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
)

// JSONArrayPush appends a value to an array at key in the JSON file.
func JSONArrayPush(filePath, key, value string) (ArrayPushResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return ArrayPushResult{}, fmt.Errorf("read: %w", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ArrayPushResult{}, fmt.Errorf("parse: %w", err)
	}

	var newVal any
	if err := json.Unmarshal([]byte(value), &newVal); err != nil {
		newVal = value
	}

	existing := doc[key]
	arr, _ := existing.([]any)
	arr = append(arr, newVal)
	doc[key] = arr

	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return ArrayPushResult{}, fmt.Errorf("marshal: %w", err)
	}
	if err := os.WriteFile(filePath, out, 0o600); err != nil { //nolint:gosec
		return ArrayPushResult{}, fmt.Errorf("write: %w", err)
	}
	return ArrayPushResult{FilePath: filePath, Key: key, Length: len(arr)}, nil
}

// JSONDeleteKey removes a top-level key from a JSON file.
func JSONDeleteKey(filePath, key string) (DeleteResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return DeleteResult{}, fmt.Errorf("read: %w", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return DeleteResult{}, fmt.Errorf("parse: %w", err)
	}
	_, existed := doc[key]
	delete(doc, key)
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return DeleteResult{}, fmt.Errorf("marshal: %w", err)
	}
	if err := os.WriteFile(filePath, out, 0o600); err != nil { //nolint:gosec
		return DeleteResult{}, fmt.Errorf("write: %w", err)
	}
	return DeleteResult{FilePath: filePath, Key: key, Deleted: existed}, nil
}

// JSONListKeys returns all top-level keys from a JSON file.
func JSONListKeys(filePath string) (SchemaResult, error) {
	raw, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return SchemaResult{}, fmt.Errorf("read: %w", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return SchemaResult{}, fmt.Errorf("parse: %w", err)
	}
	keys := make([]KeyEntry, 0, len(doc))
	for k, v := range doc {
		keys = append(keys, KeyEntry{Key: k, Type: jsonTypeName(v)})
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Key < keys[j].Key })
	return SchemaResult{FilePath: filePath, Keys: keys}, nil
}

// JSONSchema returns the inferred schema (same as list-keys for JSON).
func JSONSchema(filePath string) (SchemaResult, error) {
	return JSONListKeys(filePath)
}

func jsonTypeName(v any) string {
	if v == nil {
		return "null"
	}
	switch v.(type) {
	case bool:
		return "boolean"
	case float64:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return fmt.Sprintf("%T", v)
	}
}


