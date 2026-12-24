package icgapp

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// projectIDForm is the form of a GCP project id. A parent project name gives a scope only in this form.
var projectIDForm = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$`)

// EntityResourceKey gives the canonical resource key of an ICG entity and its reason (CD-ICG-ENTITY-IDENTITY).
// The scope is metadata.project, else the parent project entity. It equals the view icg_resource_keys.
func EntityResourceKey(e icg.Entity, parent *icg.Entity) (string, string) {
	meta := stringFields(e.Metadata)
	scope := strings.TrimSpace(meta["project"])
	if scope == "" && parent != nil && parent.TypeID == "project" {
		pm := stringFields(parent.Metadata)
		name := strings.TrimSpace(parent.Name)
		if !projectIDForm.MatchString(name) {
			name = ""
		}
		for _, s := range []string{pm["project_id"], pm["project"], name} {
			if scope = strings.TrimSpace(s); scope != "" {
				break
			}
		}
	}
	return defaultTBox.ResourceKey(icg.KeyInput{TypeID: e.TypeID, Name: e.Name, Email: meta["email"], Scope: scope})
}

// stringFields gives the string values of a JSON object. A value of another JSON type is left out, as in the view.
func stringFields(raw json.RawMessage) map[string]string {
	var m map[string]any
	out := map[string]string{}
	if json.Unmarshal(raw, &m) != nil {
		return out
	}
	for k, v := range m {
		if s, ok := v.(string); ok {
			out[k] = s
		}
	}
	return out
}
