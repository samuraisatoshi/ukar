package icgapp

import (
	"encoding/json"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// TerraformParser reads a terraform.tfstate JSON document (or the output of
// `terraform show -json`'s state) and yields ICG entities for managed resources.
type TerraformParser struct{}

type tfState struct {
	Resources []tfResource `json:"resources"`
}

type tfResource struct {
	Mode      string       `json:"mode"`
	Type      string       `json:"type"`
	Name      string       `json:"name"`
	Instances []tfInstance `json:"instances"`
}

type tfInstance struct {
	Attributes map[string]json.RawMessage `json:"attributes"`
}

// Parse implements StateParser. Only resources with mode=="managed" and a
// mapped type contribute entities; unmapped types are collected in skipped.
func (TerraformParser) Parse(data []byte, env string) ([]icg.Entity, []string, error) {
	var st tfState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, nil, fmt.Errorf("icg.import: invalid terraform state JSON: %w", err)
	}
	var entities []icg.Entity
	skipped := newStringSet()
	for _, r := range st.Resources {
		if r.Mode != "managed" {
			continue
		}
		typeID, ok := tfTypeToICG[r.Type]
		if !ok {
			skipped.add(r.Type)
			continue
		}
		for _, inst := range r.Instances {
			name := tfResourceName(typeID, inst.Attributes, r.Name)
			if name == "" {
				continue
			}
			entities = append(entities, icg.Entity{
				ID:       deriveEntityID(env, typeID, name),
				TypeID:   typeID,
				Env:      env,
				Name:     name,
				Metadata: extractMeta(inst.Attributes),
			})
		}
	}
	return entities, skipped.slice(), nil
}

// tfResourceName picks the canonical name for a resource, preferring the
// identity attribute for the type (SA email, secret id) and falling back to the
// resource block label.
func tfResourceName(typeID string, attrs map[string]json.RawMessage, fallback string) string {
	var keys []string
	switch typeID {
	case "service_account":
		keys = []string{"email", "account_id", "name"}
	case "secret":
		keys = []string{"secret_id", "name"}
	default:
		keys = []string{"name"}
	}
	for _, k := range keys {
		if v := strAttr(attrs, k); v != "" {
			return normalizeName(v)
		}
	}
	return normalizeName(fallback)
}
