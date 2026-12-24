package agentregistry

// AgentSkill represents a named capability exposed in the A2A agent card.
type AgentSkill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// AgentCard is the A2A well-known discovery document for a single agent.
// Spec: https://google.github.io/A2A/specification/
type AgentCard struct {
	Name             string       `json:"name"`
	DisplayName      string       `json:"displayName"`
	URL              string       `json:"url"`
	Capabilities     []string     `json:"capabilities"`
	Skills           []AgentSkill `json:"skills"`
	SupportedModels  []string     `json:"supportedModels"`
	SupportsStreaming bool         `json:"supportsStreaming"`
	TaskAPIVersion   string       `json:"taskApiVersion"`
}

// ProfileToCard converts an AgentProfile to an A2A AgentCard.
// If baseURL is empty the URL defaults to /a2a/{id}.
func ProfileToCard(p AgentProfile, baseURL string) AgentCard {
	// Build skills from capabilities (1-to-1 mapping).
	skills := make([]AgentSkill, 0, len(p.Capabilities))
	for _, cap := range p.Capabilities {
		skills = append(skills, AgentSkill{Name: cap, Description: cap})
	}

	// Deduplicate supported models: primary first, then fallbacks.
	seen := make(map[string]struct{})
	var models []string
	if p.ModelPrimary != "" {
		seen[p.ModelPrimary] = struct{}{}
		models = append(models, p.ModelPrimary)
	}
	for _, m := range p.ModelFallbacks {
		if _, ok := seen[m]; !ok && m != "" {
			seen[m] = struct{}{}
			models = append(models, m)
		}
	}

	return AgentCard{
		Name:             string(p.ID),
		DisplayName:      p.DisplayName,
		URL:              baseURL + "/a2a/" + string(p.ID),
		Capabilities:     p.Capabilities,
		Skills:           skills,
		SupportedModels:  models,
		SupportsStreaming: true,
		TaskAPIVersion:   "v1",
	}
}
