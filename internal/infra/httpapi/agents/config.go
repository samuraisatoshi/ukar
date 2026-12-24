package agentshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"fmt"
	"net/http"
	"os"
	"regexp"

	"gopkg.in/yaml.v3"
)

const (
	agentPortMin = 8001
	agentPortMax = 8999
)

var agentNameRE = regexp.MustCompile(`^[a-z][a-z0-9-]{1,63}$`)

// toolFilterAllowlist is the exhaustive set of glob patterns permitted in tool_filter.
// Entries outside this set are rejected to prevent arbitrary tool exposure.
var toolFilterAllowlist = map[string]struct{}{
	"deploy-*":       {},
	"kanban-*":       {},
	"kanban-card-*":  {},
	"kanban-sprint-*": {},
	"vault-*":        {},
	"context-*":      {},
	"rag-*":          {},
	"iac-*":          {},
	"file-*":         {},
	"lsp-*":          {},
	"formal-spec-*":  {},
	"sdd-*":          {},
	"domain-map-*":   {},
	"roadmap-*":      {},
	"terraform-*":    {},
	"gradle-*":       {},
	"gate-*":         {},
	"pipeline-*":     {},
	"rbac-*":         {},
	"workspace-*":    {},
	"swarm-*":        {},
	"config-read":    {},
	"healthcheck":    {},
}

type agentConfigResult struct {
	Valid    bool               `json:"valid"`
	Errors   []agentConfigIssue `json:"errors"`
	Warnings []agentConfigIssue `json:"warnings"`
}

type agentConfigIssue struct {
	Path    string `json:"path"`
	Value   string `json:"value,omitempty"`
	Message string `json:"message"`
}

type agentsFileSchema struct {
	Version string       `yaml:"version"`
	Agents  []agentEntry `yaml:"agents"`
}

type agentEntry struct {
	Name       string   `yaml:"name"`
	Domain     string   `yaml:"domain"`
	Port       int      `yaml:"port"`
	ToolFilter []string `yaml:"tool_filter"`
}

// AgentConfigHandlers serves GET /tools/agent.config.validate.
// configPath is set at construction from an env var — never from the HTTP caller.
type AgentConfigHandlers struct {
	configPath string
}

// NewAgentConfigHandlers constructs AgentConfigHandlers.
func NewAgentConfigHandlers(configPath string) *AgentConfigHandlers {
	return &AgentConfigHandlers{configPath: configPath}
}

// Register attaches the agent-config-validate endpoint to mux.
func (h *AgentConfigHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /tools/agent.config.validate", h.handleValidate)
}

func (h *AgentConfigHandlers) handleValidate(w http.ResponseWriter, r *http.Request) {
	result := validateAgentConfig(h.configPath)
	status := http.StatusOK
	if !result.Valid {
		status = http.StatusUnprocessableEntity
	}
	httputil.WriteJSON(w, status, result)
}

// validateAgentConfig reads the file at configPath and validates its contents.
// Errors never include stack traces or absolute filesystem paths.
func validateAgentConfig(configPath string) agentConfigResult {
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return agentConfigResult{
			Valid:    false,
			Errors:   []agentConfigIssue{{Path: "$", Message: "file not found"}},
			Warnings: []agentConfigIssue{},
		}
	}

	var schema agentsFileSchema
	if err := yaml.Unmarshal(raw, &schema); err != nil {
		return agentConfigResult{
			Valid:    false,
			Errors:   []agentConfigIssue{{Path: "$", Message: "invalid YAML: " + err.Error()}},
			Warnings: []agentConfigIssue{},
		}
	}

	var errs, warns []agentConfigIssue

	if len(schema.Agents) == 0 {
		warns = append(warns, agentConfigIssue{Path: "agents", Message: "no agents defined"})
	}

	portOwners := make(map[int]string) // port → first owner name
	for i, a := range schema.Agents {
		pfx := fmt.Sprintf("agents[%d]", i)

		if a.Name == "" {
			errs = append(errs, agentConfigIssue{Path: pfx + ".name", Message: "name is required"})
		} else if !agentNameRE.MatchString(a.Name) {
			errs = append(errs, agentConfigIssue{
				Path:    pfx + ".name",
				Value:   a.Name,
				Message: "name must match ^[a-z][a-z0-9-]{1,63}$",
			})
		}

		if a.Domain == "" {
			errs = append(errs, agentConfigIssue{Path: pfx + ".domain", Message: "domain is required"})
		}

		switch {
		case a.Port == 0:
			errs = append(errs, agentConfigIssue{Path: pfx + ".port", Message: "port is required"})
		case a.Port < agentPortMin || a.Port > agentPortMax:
			errs = append(errs, agentConfigIssue{
				Path:    pfx + ".port",
				Value:   fmt.Sprintf("%d", a.Port),
				Message: fmt.Sprintf("port out of range [%d,%d]", agentPortMin, agentPortMax),
			})
		default:
			if first, dup := portOwners[a.Port]; dup {
				errs = append(errs, agentConfigIssue{
					Path:    pfx + ".port",
					Value:   fmt.Sprintf("%d", a.Port),
					Message: fmt.Sprintf("duplicate port: also used by %q", first),
				})
			} else {
				portOwners[a.Port] = a.Name
			}
		}

		for j, tf := range a.ToolFilter {
			if _, ok := toolFilterAllowlist[tf]; !ok {
				errs = append(errs, agentConfigIssue{
					Path:    fmt.Sprintf("%s.tool_filter[%d]", pfx, j),
					Value:   tf,
					Message: "tool_filter entry not in allowlist",
				})
			}
		}
	}

	if errs == nil {
		errs = []agentConfigIssue{}
	}
	if warns == nil {
		warns = []agentConfigIssue{}
	}
	return agentConfigResult{Valid: len(errs) == 0, Errors: errs, Warnings: warns}
}
