package oracleaudit

import "testing"

func TestNormalizeToolName(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"dot form unchanged", "rag.vault-search", "rag.vault-search"},
		{"underscore separator normalizes to dot", "rag_vault-search", "rag.vault-search"},
		{"mcp bundle prefix stripped", "mcp__ukar-code__rag.vault-search", "rag.vault-search"},
		{"prefix and underscore combined", "mcp__ukar-data__rag_vault-search", "rag.vault-search"},
		{"uppercase folded", "RAG.Vault-Search", "rag.vault-search"},
		{"multi-segment underscore name", "workspace_kb_search", "workspace.kb.search"},
		{"already clean", "oracle.reindex-status", "oracle.reindex-status"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeToolName(tc.in); got != tc.want {
				t.Errorf("NormalizeToolName(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
