// Package httpapi_test — snake_case serialisation tests for CD-715.
// Covers: CardTask family, tokenmetrics domain structs, agent profile response DTOs.
package agentshttp_test

import (
	"encoding/json"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	"github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/tokenmetrics"
)

// newDomainAgentProfile returns a populated AgentProfile for casing tests.
func newDomainAgentProfile(id string) domain.AgentProfile {
	return domain.AgentProfile{
		ID:           domain.AgentProfileID(id),
		DisplayName:  "Test Agent",
		Role:         domain.RoleSpecialist,
		SystemPrompt: "do stuff",
		ModelPrimary: "claude-sonnet-4-6",
		Capabilities: []string{"coding"},
		AllowedTools: []string{"file_read"},
		Status:       domain.StatusActive,
		UpdatedAt:    time.Now(),
	}
}

// ── CardTask ──────────────────────────────────────────────────────────────────

func TestCardTaskCasingSnakeCase(t *testing.T) {
	task := cardtask.CardTask{
		ID:               "CT-001",
		CardID:           "CD-715",
		Status:           cardtask.StatusDraft,
		WorktreePath:     "/tmp/wt",
		ValidationReport: "ok",
		CreatedAt:        time.Now(),
		StartedAt:        time.Now(),
		ValidatedAt:      time.Now(),
	}
	m := mustMarshal(t, task)

	assertKey(t, m, "id")
	assertKey(t, m, "card_id")
	assertKey(t, m, "status")
	assertKey(t, m, "worktree_path")
	assertKey(t, m, "validation_report")
	assertKey(t, m, "created_at")
	assertKey(t, m, "started_at")
	assertKey(t, m, "validated_at")
	assertKey(t, m, "contract")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "CardID")
	refuseKey(t, m, "Status")
	refuseKey(t, m, "WorktreePath")
	refuseKey(t, m, "ValidationReport")
	refuseKey(t, m, "CreatedAt")
	refuseKey(t, m, "StartedAt")
	refuseKey(t, m, "ValidatedAt")
	refuseKey(t, m, "Contract")
}

func TestTaskContractCasingSnakeCase(t *testing.T) {
	contract := cardtask.TaskContract{
		TaskID:             "CT-001",
		CardID:             "CD-715",
		CardSummary:        "fix casing",
		Unit:               cardtask.Unit{Type: cardtask.UnitAggregate, Name: "domain/cardtask.CardTask"},
		Preconditions:      []string{"pre1"},
		Postconditions:     []string{"post1"},
		InvariantsRef:      []string{"INV-1"},
		AcceptanceCriteria: []string{"given A when B then C"},
		Dependencies:       []string{"CT-000"},
		AllowedTools:       []string{"file_read"},
	}
	m := mustMarshal(t, contract)

	assertKey(t, m, "task_id")
	assertKey(t, m, "card_id")
	assertKey(t, m, "card_summary")
	assertKey(t, m, "unit")
	assertKey(t, m, "preconditions")
	assertKey(t, m, "postconditions")
	assertKey(t, m, "invariants_ref")
	assertKey(t, m, "acceptance_criteria")
	assertKey(t, m, "dependencies")
	assertKey(t, m, "allowed_tools")

	refuseKey(t, m, "TaskID")
	refuseKey(t, m, "CardID")
	refuseKey(t, m, "CardSummary")
	refuseKey(t, m, "Unit")
	refuseKey(t, m, "Preconditions")
	refuseKey(t, m, "AcceptanceCriteria")
	refuseKey(t, m, "AllowedTools")

	// Verify Unit sub-struct.
	unit, ok := m["unit"].(map[string]any)
	if !ok {
		t.Fatalf("unit is not a map, got %T", m["unit"])
	}
	assertKey(t, unit, "type")
	assertKey(t, unit, "name")
	refuseKey(t, unit, "Type")
	refuseKey(t, unit, "Name")
}

// ── TokenRecord (camelCase — matches token.* tool request schema) ─────────────

func TestTokenRecordCasingCamelCase(t *testing.T) {
	rec := tokenmetrics.TokenRecord{
		ID:           42,
		RequestID:    "req-001",
		AgentID:      "agent-A",
		CardID:       "CD-715",
		SprintID:     "SP-1",
		Model:        "claude-sonnet-4-6",
		Operation:    tokenmetrics.OpImplementation,
		InputTokens:  1000,
		OutputTokens: 500,
		CostUSD:      0.0105,
		Timestamp:    time.Now(),
	}
	m := mustMarshal(t, rec)

	assertKey(t, m, "id")
	assertKey(t, m, "requestId")
	assertKey(t, m, "agentId")
	assertKey(t, m, "cardId")
	assertKey(t, m, "sprintId")
	assertKey(t, m, "model")
	assertKey(t, m, "operation")
	assertKey(t, m, "inputTokens")
	assertKey(t, m, "outputTokens")
	assertKey(t, m, "costUsd")
	assertKey(t, m, "timestamp")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "AgentID")
	refuseKey(t, m, "agent_id")
	refuseKey(t, m, "input_tokens")
	refuseKey(t, m, "cost_usd")
}

func TestAgentReportCasingCamelCase(t *testing.T) {
	report := tokenmetrics.AgentReport{
		AgentID:     "agent-A",
		TotalInput:  10000,
		TotalOutput: 5000,
		RecordCount: 20,
	}
	m := mustMarshal(t, report)

	assertKey(t, m, "agentId")
	assertKey(t, m, "totalInput")
	assertKey(t, m, "totalOutput")
	assertKey(t, m, "recordCount")

	refuseKey(t, m, "AgentID")
	refuseKey(t, m, "agent_id")
	refuseKey(t, m, "total_input")
	refuseKey(t, m, "record_count")
}

func TestCardReportCasingCamelCase(t *testing.T) {
	report := tokenmetrics.CardReport{
		CardID:      "CD-715",
		TotalInput:  8000,
		TotalOutput: 4000,
		RecordCount: 10,
	}
	m := mustMarshal(t, report)

	assertKey(t, m, "cardId")
	assertKey(t, m, "totalInput")
	assertKey(t, m, "totalOutput")
	assertKey(t, m, "recordCount")

	refuseKey(t, m, "CardID")
	refuseKey(t, m, "card_id")
	refuseKey(t, m, "total_input")
}

func TestSprintReportCasingCamelCase(t *testing.T) {
	report := tokenmetrics.SprintReport{
		SprintID:    "SP-001",
		TotalInput:  50000,
		TotalOutput: 25000,
		RecordCount: 100,
		CostUSD:     1.25,
		BudgetUSD:   5.0,
		AlertLevel:  "ok",
	}
	m := mustMarshal(t, report)

	assertKey(t, m, "sprintId")
	assertKey(t, m, "totalInput")
	assertKey(t, m, "totalOutput")
	assertKey(t, m, "recordCount")
	assertKey(t, m, "costUsd")
	assertKey(t, m, "budgetUsd")
	assertKey(t, m, "alertLevel")

	refuseKey(t, m, "SprintID")
	refuseKey(t, m, "sprint_id")
	refuseKey(t, m, "cost_usd")
	refuseKey(t, m, "alert_level")
}

func TestSummaryCasingCamelCase(t *testing.T) {
	s := tokenmetrics.Summary{
		TotalInput:  100000,
		TotalOutput: 50000,
		RecordCount: 200,
		AgentCount:  5,
		CardCount:   30,
		SprintCount: 3,
	}
	m := mustMarshal(t, s)

	assertKey(t, m, "totalInput")
	assertKey(t, m, "totalOutput")
	assertKey(t, m, "recordCount")
	assertKey(t, m, "agentCount")
	assertKey(t, m, "cardCount")
	assertKey(t, m, "sprintCount")

	refuseKey(t, m, "TotalInput")
	refuseKey(t, m, "total_input")
	refuseKey(t, m, "agent_count")
}

// ── Agent profile response DTOs (camelCase — matches agent_* tool schema) ──────

func TestAgentProfileResponseCasingCamelCase(t *testing.T) {
	srv, profiles := newTestServer()
	defer srv.Close()

	profiles.store["casing-agent"] = newDomainAgentProfile("casing-agent")

	resp := getURL(t, srv, "/tools/agent.profile?id=casing-agent")
	if resp.StatusCode != 200 {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	defer resp.Body.Close()

	var m map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatalf("decode: %v", err)
	}

	assertKey(t, m, "id")
	assertKey(t, m, "displayName")
	assertKey(t, m, "role")
	assertKey(t, m, "modelPrimary")
	assertKey(t, m, "capabilities")
	assertKey(t, m, "allowedTools")
	assertKey(t, m, "status")
	assertKey(t, m, "builtIn")
	assertKey(t, m, "updatedAt")
	assertKey(t, m, "systemPrompt")

	// snake_case keys must not appear.
	refuseKey(t, m, "display_name")
	refuseKey(t, m, "model_primary")
	refuseKey(t, m, "allowed_tools")
	refuseKey(t, m, "built_in")
	refuseKey(t, m, "updated_at")
	refuseKey(t, m, "system_prompt")
}

func TestAgentListResponseCasingCamelCase(t *testing.T) {
	srv, profiles := newTestServer()
	defer srv.Close()

	profiles.store["list-agent"] = newDomainAgentProfile("list-agent")

	resp := getURL(t, srv, "/tools/agent.list")
	if resp.StatusCode != 200 {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	defer resp.Body.Close()

	var env struct {
		Count int              `json:"count"`
		Items []map[string]any `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(env.Items) == 0 {
		t.Fatal("expected at least one item")
	}

	item := env.Items[0]
	// list stub emits id/displayName/status only (inline map) — camelCase,
	// resolving the original list-snake vs profile-camel inconsistency.
	assertKey(t, item, "id")
	assertKey(t, item, "displayName")
	assertKey(t, item, "status")

	refuseKey(t, item, "display_name")
}
