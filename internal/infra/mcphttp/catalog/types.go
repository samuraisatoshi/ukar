package catalog

import (
	"encoding/json"
	"sort"
	"strings"
)

// ToolStyle constants control MCP tool name serialization for strict-regex clients.
const (
	ToolStyleDot        = "dot"
	ToolStyleUnderscore = "underscore"
)

// DispatchKind identifies how a tool call translates into an ukar-core HTTP request.
type DispatchKind string

const (
	DispatchPost       DispatchKind = "post"
	DispatchGet        DispatchKind = "get"
	DispatchActionMap  DispatchKind = "action_map"
	DispatchUnwrapArgs DispatchKind = "unwrap_args"
)

// DispatchSpec describes how to map MCP tool arguments onto an ukar-core endpoint.
type DispatchSpec struct {
	Kind            DispatchKind      `json:"kind"`
	Endpoint        string            `json:"endpoint,omitempty"`
	HeaderFromField map[string]string `json:"header_from_field,omitempty"`
	RenameFields    map[string]string `json:"rename_fields,omitempty"`
	AllowFields     []string          `json:"allow_fields,omitempty"`
	Defaults        map[string]any    `json:"defaults,omitempty"`
	OmitBlankFields []string          `json:"omit_blank_fields,omitempty"`
	FixedEmptyBody  bool              `json:"fixed_empty_body,omitempty"`
	QueryFields     []string          `json:"query_fields,omitempty"`
	QueryPriority   []string          `json:"query_priority,omitempty"`
	ActionMap       map[string]string `json:"action_map,omitempty"`
	UnwrapField     string            `json:"unwrap_field,omitempty"`
}

// ToolDef holds one MCP tool definition and its dispatch specification.
type ToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
	Dispatch    DispatchSpec    `json:"dispatch"`
}

// ResourceDef holds a static MCP resource exposed under ukar://.
type ResourceDef struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	MimeType    string `json:"mime_type"`
	Text        string `json:"text"`
}

// ResourceTemplateDef holds an MCP resource template definition.
type ResourceTemplateDef struct {
	Name        string `json:"name"`
	URITemplate string `json:"uri_template"`
	Title       string `json:"title"`
	Description string `json:"description"`
	MimeType    string `json:"mime_type"`
}

// PromptArgDef describes one prompt argument.
type PromptArgDef struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
}

// PromptDef holds an SDLC MCP prompt definition.
type PromptDef struct {
	Name         string         `json:"name"`
	Title        string         `json:"title"`
	Description  string         `json:"description"`
	PlaybookType string         `json:"playbook_type"`
	RequireCard  bool           `json:"require_card"`
	Steps        []string       `json:"steps"`
	Arguments    []PromptArgDef `json:"arguments"`
}

// Catalog is the immutable build-time snapshot exported from ukar-mcp.
type Catalog struct {
	SchemaVersion     int                           `json:"schema_version"`
	ServerVersion     string                        `json:"server_version"`
	Instructions      string                        `json:"instructions"`
	ServerNames       map[string]string             `json:"server_names"`
	HotParamTools     []string                      `json:"hot_param_tools"`
	Profiles          map[string][]string           `json:"profiles"`
	Tools             map[string]ToolDef            `json:"tools"`
	ProfileOverrides  map[string]map[string]ToolDef `json:"profile_overrides"`
	StaticResources   []ResourceDef                 `json:"static_resources"`
	Playbooks         map[string]string             `json:"playbooks"`
	Principles        map[string]string             `json:"principles"`
	ResourceTemplates []ResourceTemplateDef         `json:"resource_templates"`
	Prompts           []PromptDef                   `json:"prompts"`
	underscoreIndex   map[string]map[string]string
}

// FormatToolName renders canonical using the requested MCP tool naming style.
func FormatToolName(canonical, style string) string {
	if style == ToolStyleUnderscore {
		return strings.ReplaceAll(canonical, ".", "_")
	}
	return canonical
}

// ResolveTool finds a tool in profile by exact canonical name or, when style is
// ToolStyleUnderscore, by its unique underscore alias.
func (c *Catalog) ResolveTool(profile, rawName, style string) (ToolDef, bool) {
	names, ok := c.Profiles[profile]
	if !ok {
		return ToolDef{}, false
	}
	contains := func(target string) bool {
		for _, n := range names {
			if n == target {
				return true
			}
		}
		return false
	}
	if contains(rawName) {
		return c.LookupTool(profile, rawName)
	}
	if style == ToolStyleUnderscore && c.underscoreIndex != nil {
		if perProfile, ok := c.underscoreIndex[profile]; ok {
			if canonical, found := perProfile[rawName]; found {
				return c.LookupTool(profile, canonical)
			}
		}
	}
	return ToolDef{}, false
}

// ServerName returns the MCP server name for profile.
func (c *Catalog) ServerName(profile string) (string, bool) {
	name, ok := c.ServerNames[profile]
	return name, ok
}

// ProfileNames returns the sorted list of exported MCP profile names.
func (c *Catalog) ProfileNames() []string {
	names := make([]string, 0, len(c.Profiles))
	for name := range c.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// LookupTool resolves a tool definition for profile, preferring profile overrides.
func (c *Catalog) LookupTool(profile, name string) (ToolDef, bool) {
	if ov, ok := c.ProfileOverrides[profile]; ok {
		if def, found := ov[name]; found {
			return def, true
		}
	}
	def, ok := c.Tools[name]
	return def, ok
}

// ProfileTools returns the ordered list of tool definitions for profile.
func (c *Catalog) ProfileTools(profile string) ([]ToolDef, bool) {
	names, ok := c.Profiles[profile]
	if !ok {
		return nil, false
	}
	out := make([]ToolDef, 0, len(names))
	for _, name := range names {
		if def, found := c.LookupTool(profile, name); found {
			out = append(out, def)
		}
	}
	return out, true
}
