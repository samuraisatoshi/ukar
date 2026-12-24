// Package toolname translates an MCP tool name between the spellings of the
// hosts that run UKAR: Claude Code writes mcp__<server>__<tool>, OpenCode V2
// writes <server>_<tool>. Pure value logic, standard library only.
//
// Rule doc: docs/oracle-guides/oracle-guide-tool-names-by-host.md.
package toolname

import (
	"errors"
	"fmt"
	"strings"
)

// Host names a client that spells tool names its own way.
type Host string

const (
	ClaudeCode Host = "claude-code"
	OpenCode   Host = "opencode"
)

// ErrInvalid is wrapped by every refusal: a name is never guessed.
var ErrInvalid = errors.New("toolname: not a recognised MCP tool name")

const claudePrefix = "mcp__"

// Ref is an immutable reference to one tool of one server. The zero Ref is
// invalid; build one with New or Parse.
type Ref struct{ server, tool string }

// New validates a server and a tool. A server is letters, digits and hyphens
// only (so its end is unambiguous in both spellings); a tool is letters,
// digits, underscores and hyphens and starts with a letter or a digit.
func New(server, tool string) (Ref, error) {
	if server == "" || !onlyChars(server, false) {
		return Ref{}, fmt.Errorf("%w: server %q must be non-empty letters, digits and hyphens", ErrInvalid, server)
	}
	if tool == "" || !onlyChars(tool, true) || tool[0] == '_' || tool[0] == '-' {
		return Ref{}, fmt.Errorf("%w: tool %q must be non-empty, start with a letter or digit and hold letters, digits, _ and -", ErrInvalid, tool)
	}
	return Ref{server: server, tool: tool}, nil
}

// Parse reads either spelling. A name that starts with mcp__ is Claude Code:
// the first "__" after the prefix ends the server. Any other name is OpenCode:
// the first "_" ends the server.
func Parse(name string) (Ref, error) {
	if rest, ok := strings.CutPrefix(name, claudePrefix); ok {
		server, tool, found := strings.Cut(rest, "__")
		if !found {
			return Ref{}, fmt.Errorf("%w: %q has no \"__\" after the server", ErrInvalid, name)
		}
		return New(server, tool)
	}
	server, tool, found := strings.Cut(name, "_")
	if !found {
		return Ref{}, fmt.Errorf("%w: %q has no \"_\" after the server", ErrInvalid, name)
	}
	return New(server, tool)
}

// Server is the MCP server name (e.g. ukar-kanban).
func (r Ref) Server() string { return r.server }

// Tool is the tool name inside its server (e.g. cardtask_decompose).
func (r Ref) Tool() string { return r.tool }

// Spell writes the reference the way host h does.
func (r Ref) Spell(h Host) (string, error) {
	if r.server == "" {
		return "", fmt.Errorf("%w: zero reference", ErrInvalid)
	}
	switch h {
	case ClaudeCode:
		return claudePrefix + r.server + "__" + r.tool, nil
	case OpenCode:
		return r.server + "_" + r.tool, nil
	}
	return "", fmt.Errorf("toolname: unknown host %q", h)
}

// onlyChars reports whether s holds only letters, digits and hyphens, plus
// underscores when allowUnderscore is set.
func onlyChars(s string, allowUnderscore bool) bool {
	for _, c := range s {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-':
		case c == '_' && allowUnderscore:
		default:
			return false
		}
	}
	return true
}
