package ragapp

import "testing"

func boostFor(query string, meta map[string]string) float32 {
	return oracleKeywordBoost(tokenSet(normalizeOracleTokens(query)), meta)
}

// CD-1167: naming a tool boosts its owning guide, separator-insensitive.
func TestOracleBoost_ToolMatchSeparatorInsensitive(t *testing.T) {
	meta := map[string]string{"related_tools": `["agent_send","agent_broadcast"]`}
	underscore := boostFor("como usar agent_broadcast", meta)
	dot := boostFor("como usar agent.broadcast", meta)
	hyphen := boostFor("como usar agent-broadcast", meta)
	spaced := boostFor("agent broadcast para todos", meta)
	if underscore <= 0 {
		t.Fatalf("expected boost for agent_broadcast, got %v", underscore)
	}
	if dot != underscore || hyphen != underscore || spaced != underscore {
		t.Fatalf("separators must be equivalent: _=%v .=%v -=%v space=%v", underscore, dot, hyphen, spaced)
	}
}

// CD-1236: only a FULL tool-name match boosts; a partial (one shared token) match
// contributes nothing, so a generic token cannot promote unrelated guides.
func TestOracleBoost_FullMatchOnly(t *testing.T) {
	meta := map[string]string{"related_tools": `["agent_broadcast"]`}
	full := boostFor("agent broadcast", meta)    // both tokens present
	partial := boostFor("fazer broadcast", meta) // "agent" absent → no tool boost
	if full <= 0 {
		t.Fatalf("full tool match must boost, got %v", full)
	}
	if partial != 0 {
		t.Fatalf("partial tool match must NOT boost, got %v", partial)
	}
}

// CD-1236: a generic shared token ("workspace") must not saturate the cap by
// partially matching many workspace_* tools.
func TestOracleBoost_GenericTokenNoFalsePromote(t *testing.T) {
	meta := map[string]string{"related_tools": `["workspace_kb-add","workspace_kb-get","workspace_kb-list","workspace_kb-search"]`}
	if b := boostFor("como fazer broadcast para todos no workspace", meta); b != 0 {
		t.Fatalf("generic 'workspace' token must not boost workspace_* tools (got %v)", b)
	}
}

// CD-1236: tool_name is the guide slug (e.g. "workspace-kb" → ["workspace"]) and must
// NOT be used for tool matching — otherwise a generic query token false-matches it.
func TestOracleBoost_ToolNameSlugNotMatched(t *testing.T) {
	meta := map[string]string{"tool_name": "workspace-kb", "related_tools": `["workspace_kb-add"]`}
	if b := boostFor("broadcast para todos no workspace", meta); b != 0 {
		t.Fatalf("guide slug tool_name must not tool-boost on generic token (got %v)", b)
	}
}

// CD-1167: unrelated queries get no tool boost (no false promotion).
func TestOracleBoost_NoMatchNoBoost(t *testing.T) {
	meta := map[string]string{"related_tools": `["iac_config-manage"]`, "title": "iac config"}
	if b := boostFor("como fazer deploy no cloud run", meta); b != 0 {
		t.Fatalf("unrelated query must not boost, got %v", b)
	}
}

// CD-1167: boosts are capped so lexical never fully overrides semantics.
func TestOracleBoost_Capped(t *testing.T) {
	meta := map[string]string{
		"related_tools":  `["agent_send","agent_broadcast","agent_route","agent_handoff","agent_roster","agent_iam"]`,
		"title":          "agent comm broadcast route handoff roster send",
		"search_phrases": "agent send broadcast route handoff roster iam workspace alias",
	}
	b := boostFor("agent send broadcast route handoff roster iam workspace alias", meta)
	if b > oracleToolCap+oraclePhraseCap {
		t.Fatalf("boost %v exceeds caps %v", b, oracleToolCap+oraclePhraseCap)
	}
}

// CD-1167: phrase overlap (title/tags/search_phrases) adds a small bonus even without
// a tool token match.
func TestOracleBoost_PhraseOverlap(t *testing.T) {
	meta := map[string]string{"search_phrases": "broadcast para todos os agentes do workspace"}
	if b := boostFor("broadcast workspace", meta); b <= 0 {
		t.Fatalf("expected phrase overlap boost, got %v", b)
	}
}
