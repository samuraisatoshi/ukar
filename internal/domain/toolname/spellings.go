package toolname

// HostSpellings lists the same tools spelled for every host. ClaudeCode[i] and
// OpenCode[i] are the same tool; a name that is not a recognised MCP tool name
// is never guessed and goes to Unrecognised unchanged. JSON tags use snake_case.
type HostSpellings struct {
	ClaudeCode   []string `json:"claude_code"`
	OpenCode     []string `json:"opencode"`
	Unrecognised []string `json:"unrecognised,omitempty"`
}

// SpellAll converts every name, keeping the input order. It never fails: the
// names it refuses are reported in Unrecognised so the caller still sees them.
func SpellAll(names []string) HostSpellings {
	out := HostSpellings{ClaudeCode: []string{}, OpenCode: []string{}}
	for _, name := range names {
		ref, err := Parse(name)
		if err != nil {
			out.Unrecognised = append(out.Unrecognised, name)
			continue
		}
		claude, _ := ref.Spell(ClaudeCode)
		opencode, _ := ref.Spell(OpenCode)
		out.ClaudeCode = append(out.ClaudeCode, claude)
		out.OpenCode = append(out.OpenCode, opencode)
	}
	return out
}
