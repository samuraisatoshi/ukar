// Package tokenmetrics defines the domain model for LLM token usage tracking.
package tokenmetrics

import (
	"strings"
	"time"
)

// Operation classifies the purpose of an LLM call.
type Operation string

const (
	OpGrooming       Operation = "grooming"
	OpImplementation Operation = "implementation"
	OpReview         Operation = "review"
	OpFix            Operation = "fix"
	OpDocumentation  Operation = "documentation"
	OpResearch       Operation = "research"
	OpPlanning       Operation = "planning"
	OpUnknown        Operation = "unknown"
)

// ModelCost holds per-token USD pricing for a model (per 1M tokens).
type ModelCost struct {
	InputPerM  float64
	OutputPerM float64
}

// modelCostTable maps known model IDs to their Anthropic pricing.
var modelCostTable = map[string]ModelCost{
	"claude-opus-4-8":           {InputPerM: 15.00, OutputPerM: 75.00},
	"claude-sonnet-4-6":         {InputPerM: 3.00, OutputPerM: 15.00},
	"claude-haiku-4-5-20251001": {InputPerM: 0.80, OutputPerM: 4.00},
}

// defaultModelCost is used when the model is not in the table.
var defaultModelCost = ModelCost{InputPerM: 3.00, OutputPerM: 15.00}

// ComputeCostUSD returns the USD cost for the given token counts and model.
// The lookup falls back to the base model id when the exact id is absent: a
// context-tier suffix like "[1m]" (e.g. "claude-opus-4-8[1m]") resolves to the
// base model's pricing instead of the default, so 1M-context sessions are not
// under-costed (CD-776). Unknown models still use defaultModelCost.
func ComputeCostUSD(model string, inputTokens, outputTokens int64) float64 {
	mc, ok := modelCostTable[model]
	if !ok {
		mc, ok = modelCostTable[baseModelID(model)]
	}
	if !ok {
		mc = defaultModelCost
	}
	return (float64(inputTokens)*mc.InputPerM + float64(outputTokens)*mc.OutputPerM) / 1_000_000
}

// baseModelID strips a trailing context-tier suffix in square brackets
// (e.g. "claude-opus-4-8[1m]" → "claude-opus-4-8"). Returns model unchanged when
// no such suffix is present.
func baseModelID(model string) string {
	if i := strings.IndexByte(model, '['); i > 0 {
		return model[:i]
	}
	return model
}

// TokenRecord captures a single LLM token usage event.
// JSON tags use camelCase (CD-715), matching the token.* MCP tool request schema
// (agentId/cardId/sprintId). Persistence is column-scanned (not JSONB), so tags
// only affect HTTP responses.
type TokenRecord struct {
	ID int64 `json:"id"`
	// RequestID is the idempotency key (e.g. the LLM api_request id). When
	// non-empty it dedups re-delivered/shared-id events at the persistence
	// boundary (CD-670, proving CD-669 NoDoubleCount). Empty = legacy/always-insert.
	RequestID    string    `json:"requestId,omitempty"`
	AgentID      string    `json:"agentId"`
	CardID       string    `json:"cardId,omitempty"`
	SprintID     string    `json:"sprintId,omitempty"`
	Model        string    `json:"model"`
	Operation    Operation `json:"operation"`
	InputTokens  int64     `json:"inputTokens"`
	OutputTokens int64     `json:"outputTokens"`
	CostUSD      float64   `json:"costUsd"`
	Timestamp    time.Time `json:"timestamp"`
}

// TotalTokens returns the sum of input and output tokens.
func (r TokenRecord) TotalTokens() int64 {
	return r.InputTokens + r.OutputTokens
}

// AgentReport holds aggregated metrics for a single agent.
// JSON tags use camelCase (CD-715).
type AgentReport struct {
	AgentID     string `json:"agentId"`
	TotalInput  int64  `json:"totalInput"`
	TotalOutput int64  `json:"totalOutput"`
	RecordCount int64   `json:"recordCount"`
	CostUSD     float64 `json:"costUsd"`
}

// TotalTokens returns the combined token count for the agent.
func (r AgentReport) TotalTokens() int64 {
	return r.TotalInput + r.TotalOutput
}

// CardReport holds aggregated metrics for a single kanban card.
// JSON tags use camelCase (CD-715).
type CardReport struct {
	CardID      string `json:"cardId"`
	TotalInput  int64  `json:"totalInput"`
	TotalOutput int64  `json:"totalOutput"`
	RecordCount int64   `json:"recordCount"`
	CostUSD     float64 `json:"costUsd"`
}

// TotalTokens returns the combined token count for the card.
func (r CardReport) TotalTokens() int64 {
	return r.TotalInput + r.TotalOutput
}

// SprintReport holds aggregated metrics for a sprint.
// JSON tags use camelCase (CD-715).
type SprintReport struct {
	SprintID    string  `json:"sprintId"`
	TotalInput  int64   `json:"totalInput"`
	TotalOutput int64   `json:"totalOutput"`
	RecordCount int64   `json:"recordCount"`
	CostUSD     float64 `json:"costUsd"`
	BudgetUSD   float64 `json:"budgetUsd,omitempty"`
	AlertLevel  string  `json:"alertLevel,omitempty"` // "ok" | "warn" | "exceeded"
}

// TotalTokens returns the combined token count for the sprint.
func (r SprintReport) TotalTokens() int64 {
	return r.TotalInput + r.TotalOutput
}

// Summary holds workspace-wide aggregated metrics.
// JSON tags use camelCase (CD-715).
type Summary struct {
	TotalInput  int64 `json:"totalInput"`
	TotalOutput int64 `json:"totalOutput"`
	RecordCount int64 `json:"recordCount"`
	AgentCount  int64 `json:"agentCount"`
	CardCount   int64 `json:"cardCount"`
	SprintCount int64   `json:"sprintCount"`
	CostUSD     float64 `json:"costUsd"`
}

// TotalTokens returns workspace total tokens.
func (s Summary) TotalTokens() int64 {
	return s.TotalInput + s.TotalOutput
}

// EpicReport holds aggregated metrics for a kanban epic, summed across the
// usage of its cards. Token records carry no epic_id (CD-735), so the epic's
// card set is resolved on the kanban side and the totals aggregated here.
type EpicReport struct {
	EpicID      string       `json:"epicId"`
	TotalInput  int64        `json:"totalInput"`
	TotalOutput int64        `json:"totalOutput"`
	RecordCount int64        `json:"recordCount"`
	CostUSD     float64      `json:"costUsd"`
	CardCount   int64        `json:"cardCount"`
	Cards       []CardReport `json:"cards"`
}

// TotalTokens returns the combined token count for the epic.
func (r EpicReport) TotalTokens() int64 {
	return r.TotalInput + r.TotalOutput
}