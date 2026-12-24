package icgapp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// CAIParser reads a GCP Cloud Asset Inventory export in NDJSON form (one asset
// object per line, as produced by `gcloud asset export`) and yields ICG
// entities for the mapped asset types.
type CAIParser struct{}

type caiAsset struct {
	Name      string `json:"name"`
	AssetType string `json:"asset_type"`
	Resource  struct {
		Data map[string]json.RawMessage `json:"data"`
	} `json:"resource"`
}

// caiMaxLine bounds a single NDJSON line; CAI resource.data blobs can be large.
const caiMaxLine = 8 * 1024 * 1024

// Parse implements StateParser. Blank lines are ignored; a malformed line fails
// the whole import with its line number for diagnosis.
func (CAIParser) Parse(data []byte, env string) ([]icg.Entity, []string, error) {
	var entities []icg.Entity
	skipped := newStringSet()
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), caiMaxLine)
	line := 0
	for sc.Scan() {
		line++
		raw := bytes.TrimSpace(sc.Bytes())
		if len(raw) == 0 {
			continue
		}
		var a caiAsset
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, nil, fmt.Errorf("icg.import: invalid CAI NDJSON at line %d: %w", line, err)
		}
		typeID, ok := caiTypeToICG[a.AssetType]
		if !ok {
			skipped.add(a.AssetType)
			continue
		}
		name := caiResourceName(typeID, a)
		if name == "" {
			continue
		}
		entities = append(entities, icg.Entity{
			ID:       deriveEntityID(env, typeID, name),
			TypeID:   typeID,
			Env:      env,
			Name:     name,
			Metadata: extractMeta(a.Resource.Data),
		})
	}
	if err := sc.Err(); err != nil {
		return nil, nil, fmt.Errorf("icg.import: reading CAI NDJSON: %w", err)
	}
	return entities, skipped.slice(), nil
}

// caiResourceName resolves the canonical name from resource.data, preferring
// the type's identity field, then the asset's full resource path.
func caiResourceName(typeID string, a caiAsset) string {
	var keys []string
	switch typeID {
	case "service_account":
		keys = []string{"email", "name"}
	default:
		keys = []string{"name", "displayName"}
	}
	for _, k := range keys {
		if v := strAttr(a.Resource.Data, k); v != "" {
			return normalizeName(v)
		}
	}
	return normalizeName(a.Name)
}
