package kbhttp

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// cardfull_test.go — CD-WEB-023/CD-WEB-024: kanban.card-get's full=true branch
// used to marshal the raw kanban.Card domain struct directly. That struct has
// no json tags, so the wire response came back in PascalCase ("ScopeDoc",
// "GitState": {"CommittedAt": ...}) while every client (ukar-web's CardDTO,
// and the Slim Response's own cardSlim) was written against snake_case —
// confirmed live: the SPA's card-detail panel had been silently unable to
// render DependsOn/GitState/ScopeDoc for any card. toFullCard/cardFull fixes
// this by giving the full response the same tagged-struct treatment as the
// slim one.
func TestToFullCard_MarshalsSnakeCaseKeysMatchingTheClientDTO(t *testing.T) {
	committedAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	pushedAt := committedAt.Add(time.Hour)
	c := kanban.Card{
		ID:          "CD-WEB-024",
		Title:       "Scope doc viewer",
		Description: "desc",
		Status:      kanban.StatusDoing,
		Priority:    kanban.PriorityHigh,
		EpicID:      "EP-WEB-BOARD",
		SprintID:    "SP-WEB-W3-BOARD",
		Agent:       "claude",
		ScopeDoc:    "12-Scope-Docs/CD-WEB-024-scope-doc-viewer.md",
		Branch:      "feature/CD-WEB-023-024-DETAIL-GITSTATE-SCOPEDOC",
		DependsOn:   []string{"CD-WEB-009"},
		GitState: kanban.GitStateSnapshot{
			CommittedAt: &committedAt,
			PushedAt:    &pushedAt,
			MergedAt:    nil,
		},
	}

	raw, err := json.Marshal(toFullCard(c))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	for _, key := range []string{"id", "title", "scope_doc", "branch", "depends_on", "git_state"} {
		if _, ok := m[key]; !ok {
			t.Errorf("expected snake_case key %q in response, got keys: %v", key, m)
		}
	}
	for _, badKey := range []string{"ID", "ScopeDoc", "Branch", "DependsOn", "GitState"} {
		if _, ok := m[badKey]; ok {
			t.Errorf("unexpected PascalCase key %q leaked into the response — this is the exact regression being fixed", badKey)
		}
	}

	gitState, ok := m["git_state"].(map[string]any)
	if !ok {
		t.Fatalf("git_state is not an object: %v", m["git_state"])
	}
	if _, ok := gitState["committed_at"]; !ok {
		t.Errorf("git_state missing snake_case committed_at: %v", gitState)
	}
	if _, ok := gitState["merged_at"]; ok {
		t.Errorf("git_state.merged_at should be omitted when nil (omitempty), got: %v", gitState)
	}

	if m["scope_doc"] != c.ScopeDoc {
		t.Errorf("scope_doc = %v, want %v", m["scope_doc"], c.ScopeDoc)
	}
	dependsOn, _ := m["depends_on"].([]any)
	if len(dependsOn) != 1 || dependsOn[0] != "CD-WEB-009" {
		t.Errorf("depends_on = %v, want [CD-WEB-009]", m["depends_on"])
	}
}
