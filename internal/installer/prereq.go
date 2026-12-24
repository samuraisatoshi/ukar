package installer

import (
	"fmt"
	"strings"
)

var requiredTools = []struct {
	name    string
	cmd     string
	version func() string
	hint    string
}{
	{
		name: "Git",
		cmd:  "git",
		version: func() string {
			v, _ := commandOutput("git", "--version")
			return strings.TrimPrefix(v, "git version ")
		},
		hint: "https://git-scm.com",
	},
	{
		name: "Claude Code CLI",
		cmd:  "claude",
		version: func() string {
			v, _ := commandOutput("claude", "--version")
			return v
		},
		hint: "npm install -g @anthropic-ai/claude-code",
	},
	{
		name: "opencode CLI",
		cmd:  "opencode",
		version: func() string {
			v, _ := commandOutput("opencode", "--version")
			return v
		},
		hint: "npm install -g opencode-ai",
	},
	{
		name: "Node.js",
		cmd:  "node",
		version: func() string {
			v, _ := commandOutput("node", "--version")
			return v
		},
		hint: "https://nodejs.org",
	},
	{
		name: "PostgreSQL",
		cmd:  "psql",
		version: func() string {
			v, _ := commandOutput("psql", "--version")
			if v != "" {
				parts := strings.Fields(v)
				if len(parts) >= 3 {
					return parts[2]
				}
			}
			return ""
		},
		hint: "brew install postgresql@17 pgvector (macOS) / apt-get install postgresql (Linux)",
	},
	{
		name: "Ollama",
		cmd:  "ollama",
		version: func() string {
			v, _ := commandOutput("ollama", "--version")
			return strings.TrimPrefix(v, "ollama version is ")
		},
		hint: "https://ollama.com",
	},
	{
		name: "tlc-rs (TLA+, 0.3.0 or later)",
		cmd:  "tlc-rs",
		version: func() string {
			out, err := commandOutput("tlc-rs", "-h")
			if err != nil {
				return "present"
			}
			if i := strings.LastIndex(out, "release:tlc-rs "); i >= 0 {
				if f := strings.Fields(out[i+len("release:tlc-rs "):]); len(f) > 0 {
					return f[0]
				}
			}
			return "present"
		},
		hint: "brew install samuraisatoshi/tap/tlc-rs (upgrade: brew upgrade tlc-rs)",
	},
}

func CheckPrereqs() (PrereqSummary, error) {
	summary := PrereqSummary{AllGood: true}

	summary.Items = append(summary.Items, PrereqItem{
		Name:      fmt.Sprintf("OS: %s (arch: %s)", DetectOS(), archName()),
		Available: true,
	})

	for _, t := range requiredTools {
		item := PrereqItem{Name: t.name, Hint: t.hint}
		if commandExists(t.cmd) {
			item.Available = true
			item.Version = t.version()
		} else {
			item.Available = false
			summary.AllGood = false
		}
		summary.Items = append(summary.Items, item)
	}

	return summary, nil
}

func archName() string {
	v, _ := commandOutput("uname", "-m")
	if v == "" {
		return "unknown"
	}
	return v
}
