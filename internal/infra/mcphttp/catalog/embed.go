// Package catalog embeds the build-time MCP tool catalog exported from ukar-mcp.
package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

//go:embed tool-catalog.json
var embeddedJSON []byte

var (
	cachedOnce sync.Once
	cachedCat  *Catalog
	cachedErr  error
)

// Load returns the validated, process-wide embedded MCP catalog.
func Load() (*Catalog, error) {
	cachedOnce.Do(func() {
		cachedCat, cachedErr = Parse(embeddedJSON)
	})
	return cachedCat, cachedErr
}

// Parse decodes and validates a catalog JSON payload.
func Parse(data []byte) (*Catalog, error) {
	var cat Catalog
	if err := json.Unmarshal(data, &cat); err != nil {
		return nil, fmt.Errorf("mcphttp/catalog: decode catalog: %w", err)
	}
	if err := validate(&cat); err != nil {
		return nil, err
	}
	if err := buildUnderscoreIndex(&cat); err != nil {
		return nil, err
	}
	return &cat, nil
}

func buildUnderscoreIndex(cat *Catalog) error {
	perProfile := make(map[string]map[string]string, len(cat.Profiles))
	for profile, names := range cat.Profiles {
		idx := make(map[string]string, len(names))
		for _, canonical := range names {
			alias := strings.ReplaceAll(canonical, ".", "_")
			if prev, exists := idx[alias]; exists && prev != canonical {
				return fmt.Errorf("mcphttp/catalog: underscore collision in profile %q between %q and %q (%q)", profile, prev, canonical, alias)
			}
			idx[alias] = canonical
		}
		perProfile[profile] = idx
	}
	cat.underscoreIndex = perProfile
	return nil
}

func validate(cat *Catalog) error {
	if cat.SchemaVersion != 1 {
		return fmt.Errorf("mcphttp/catalog: unsupported schema_version %d", cat.SchemaVersion)
	}
	if len(cat.Profiles) == 0 {
		return fmt.Errorf("mcphttp/catalog: catalog contains no profiles")
	}
	for profile, names := range cat.Profiles {
		if len(names) == 0 {
			return fmt.Errorf("mcphttp/catalog: profile %q is empty", profile)
		}
		if _, ok := cat.ServerNames[profile]; !ok {
			return fmt.Errorf("mcphttp/catalog: profile %q missing server_names entry", profile)
		}
		seen := make(map[string]struct{}, len(names))
		for _, name := range names {
			if _, dup := seen[name]; dup {
				return fmt.Errorf("mcphttp/catalog: duplicate tool %q in profile %q", name, profile)
			}
			seen[name] = struct{}{}
			if _, ok := cat.LookupTool(profile, name); !ok {
				return fmt.Errorf("mcphttp/catalog: missing tool definition %q for profile %q", name, profile)
			}
		}
	}
	return nil
}
