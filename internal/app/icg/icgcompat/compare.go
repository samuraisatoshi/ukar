// Package icgcompat freezes the ICG outputs of one revision and checks that a later revision keeps them.
// The rules are in obsidian-vault/12-Scope-Docs/CD-ICG-COMPAT-DIFFERENTIAL.md.
package icgcompat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
)

// Diff is one place where the new output does not keep the old output.
type Diff struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

func (d Diff) String() string { return d.Path + ": " + d.Reason }

// DictPaths are the capture maps whose keys are data (file names), not field names.
// Their key set must stay the same: a new file is a changed output.
var DictPaths = []string{
	"$.targets[].codegen_preview.value",
	"$.targets[].deploy_scripts.cloudbuild.value.files",
	"$.targets[].deploy_scripts.shell.value.files",
	"$.targets[].deploy_scripts.gcloud.value.files",
}

// Compare applies the expand-only contract to two capture documents, with DictPaths.
func Compare(oldJSON, newJSON []byte) ([]Diff, error) {
	return CompareWith(oldJSON, newJSON, DictPaths)
}

// CompareWith applies the expand-only contract to two JSON documents.
// An old key must stay with a byte-equal value, and an array must keep its length.
// A new key passes only when the old document never has that key name at the same path (array indexes collapsed).
// That rule catches an omitempty field that goes from absent to present.
// A map at one of dictPaths must keep the same key set.
func CompareWith(oldJSON, newJSON []byte, dictPaths []string) ([]Diff, error) {
	oldVal, err := decode(oldJSON)
	if err != nil {
		return nil, fmt.Errorf("icgcompat: decode old document: %w", err)
	}
	newVal, err := decode(newJSON)
	if err != nil {
		return nil, fmt.Errorf("icgcompat: decode new document: %w", err)
	}
	c := comparer{seen: map[string]map[string]bool{}, dict: map[string]bool{}}
	for _, p := range dictPaths {
		c.dict[p] = true
	}
	c.collect("$", oldVal)
	c.walk("$", "$", oldVal, newVal)
	return c.out, nil
}

func decode(doc []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

type comparer struct {
	seen map[string]map[string]bool // collapsed path -> key names in the old document
	dict map[string]bool
	out  []Diff
}

// collect records each key name of the old document at its collapsed path.
func (c *comparer) collect(cpath string, v any) {
	switch x := v.(type) {
	case map[string]any:
		if c.seen[cpath] == nil {
			c.seen[cpath] = map[string]bool{}
		}
		for k, child := range x {
			c.seen[cpath][k] = true
			c.collect(cpath+"."+k, child)
		}
	case []any:
		for _, child := range x {
			c.collect(cpath+"[]", child)
		}
	}
}

func (c *comparer) add(path, reason string) { c.out = append(c.out, Diff{Path: path, Reason: reason}) }

func (c *comparer) walk(path, cpath string, oldVal, newVal any) {
	switch ov := oldVal.(type) {
	case map[string]any:
		nv, ok := newVal.(map[string]any)
		if !ok {
			c.add(path, "type changed from object to "+kindOf(newVal))
			return
		}
		c.walkObject(path, cpath, ov, nv)
	case []any:
		nv, ok := newVal.([]any)
		if !ok {
			c.add(path, "type changed from array to "+kindOf(newVal))
			return
		}
		if len(nv) != len(ov) {
			c.add(path, fmt.Sprintf("array length changed from %d to %d", len(ov), len(nv)))
			return
		}
		for i := range ov {
			c.walk(fmt.Sprintf("%s[%d]", path, i), cpath+"[]", ov[i], nv[i])
		}
	default:
		ob, oErr := json.Marshal(oldVal)
		nb, nErr := json.Marshal(newVal)
		if oErr != nil || nErr != nil {
			c.add(path, fmt.Sprintf("cannot encode scalar: %v %v", oErr, nErr))
			return
		}
		if !bytes.Equal(ob, nb) {
			oc, nc := clipPair(ob, nb)
			c.add(path, fmt.Sprintf("value changed from %s to %s", oc, nc))
		}
	}
}

func (c *comparer) walkObject(path, cpath string, ov, nv map[string]any) {
	for _, k := range sortedKeys(ov) {
		child, present := nv[k]
		if !present {
			c.add(path+"."+k, "key removed")
			continue
		}
		c.walk(path+"."+k, cpath+"."+k, ov[k], child)
	}
	for _, k := range sortedKeys(nv) {
		if _, inOld := ov[k]; inOld {
			continue
		}
		switch {
		case c.dict[cpath]:
			c.add(path+"."+k, "entry added to a data map")
		case c.seen[cpath][k]:
			c.add(path+"."+k, "old field appeared where the old output omits it")
		}
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func kindOf(v any) string {
	switch v.(type) {
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case nil:
		return "null"
	default:
		return "scalar"
	}
}

// clipPair shows a short window of both values that starts just before their first different byte.
func clipPair(a, b []byte) (string, string) {
	const limit, lead = 120, 20
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	start := max(0, i-lead)
	return window(a, start, limit), window(b, start, limit)
}

func window(b []byte, start, limit int) string {
	end := min(len(b), start+limit)
	s := string(b[start:end])
	if start > 0 {
		s = "..." + s
	}
	if end < len(b) {
		s += "..."
	}
	return s
}
