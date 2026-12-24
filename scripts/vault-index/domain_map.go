package main

import "strings"

// domainByEpic maps a frontmatter epic_id to a domain tag. epic_id is the
// strongest domain signal, so it is consulted before card_id and path.
var domainByEpic = map[string]string{
	"EP-079": "rag", "EP-002": "rag",
	"EP-078": "governance", "EP-076": "governance",
	"EP-077": "governance", "EP-075": "governance",
	"EP-074": "workspace",
	"EP-073": "kanban",
	"EP-072": "governance",
	"EP-071": "exec",
	"EP-070": "mcp", "EP-RF1": "mcp", "EP-RF2": "mcp",
	"EP-RF3": "mcp", "EP-RF4": "mcp", "EP-RF5": "mcp",
	"EP-034": "security",
	"EP-008": "core", "EP-009": "core",
}

// domainByCard maps specific frontmatter card_ids to a domain tag, used when no
// epic_id is present. Exact matches take precedence over the CD-7xx prefix range
// in inferDomain (e.g. CD-733 → "mcp" wins over the CD-7xx → "deploy" range).
var domainByCard = map[string]string{
	"CD-838": "rag", "CD-839": "rag", "CD-840": "rag",
	"CD-841": "rag", "CD-842": "rag", "CD-684": "rag",
	"CD-830": "security", "CD-831": "security", "CD-832": "security",
	"CD-833": "security", "CD-834": "security", "CD-835": "security",
	"CD-836": "security", "CD-837": "security",
	"CD-816": "governance", "CD-814": "governance", "CD-812": "governance",
	"CD-810": "governance", "CD-811": "governance",
	"CD-733": "mcp",
}

// domainByDir maps a top-level vault directory to a domain tag, used as the
// final fallback when frontmatter carries no recognized domain signal.
var domainByDir = map[string]string{
	"12-Scope-Docs":       "scope-doc",
	"11-Domain-Reference": "domain",
	"13-Formal-Specs":     "formal-spec",
	"09-Dashboards":       "dashboard",
	"tool-reference":      "tools",
	"architecture":        "architecture",
	"patterns":            "patterns",
	"cards":               "general",
	"handoffs":            "general",
	"Ideas":               "general",
}

// inferDomain returns the domain tag for a vault document.
// Priority: frontmatter domain: (explicit) → epic_id → card_id (exact, then
// CD-7xx range) → path top directory → "general".
func inferDomain(rel string, front map[string]string) string {
	if d := front["domain"]; d != "" {
		return d
	}
	if d, ok := domainByEpic[front["epic_id"]]; ok {
		return d
	}
	if card := front["card_id"]; card != "" {
		if d, ok := domainByCard[card]; ok {
			return d
		}
		if strings.HasPrefix(card, "CD-7") {
			return "deploy"
		}
	}
	top := rel
	if i := strings.IndexByte(rel, '/'); i >= 0 {
		top = rel[:i]
	}
	if d, ok := domainByDir[top]; ok {
		return d
	}
	return "general"
}
