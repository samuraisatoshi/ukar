// Package mcppolicy implements tool output classification, budgets, structural
// capping, deduplication, and hot parameter schema extension in pure Go.
package mcppolicy

import (
	"regexp"
	"strings"
)

// ToolClass groups tools by output budget and capping rules.
type ToolClass string

const (
	ClassMutation ToolClass = "mutation"
	ClassGet      ToolClass = "get"
	ClassList     ToolClass = "list"
	ClassSearch   ToolClass = "search"
	ClassRead     ToolClass = "read"
	ClassExec     ToolClass = "exec"
	ClassOther    ToolClass = "other"
	ClassRaw      ToolClass = "raw"
)

// TotalTokens is the default cap for any non-raw result.
const TotalTokens = 1500

// ErrorTokens is the cap for error text and error-like results.
const ErrorTokens = 400

// ClassBudget defines the token, row, and line limits for one tool class.
type ClassBudget struct {
	Tokens   int
	Rows     int
	Lines    int
	Uncapped bool
}

// ClassBudgets maps each tool class to its default output budget.
var ClassBudgets = map[ToolClass]ClassBudget{
	ClassMutation: {Tokens: 60},
	ClassGet:      {Tokens: 300},
	ClassList:     {Tokens: TotalTokens, Rows: 25},
	ClassSearch:   {Tokens: TotalTokens, Rows: 10},
	ClassRead:     {Tokens: TotalTokens, Lines: 120},
	ClassExec:     {Tokens: TotalTokens},
	ClassOther:    {Tokens: TotalTokens},
	ClassRaw:      {Tokens: TotalTokens, Uncapped: true},
}

var (
	mcpPrefixRE = regexp.MustCompile(`^mcp__.+?__`)
	partSplitRE = regexp.MustCompile(`[_.-]+`)

	mutationVerbs = wordSet(`create add set update move delete remove assign start finish complete
		fail pass skip activate deactivate close record register deregister send write edit append seal
		approve reject promote merge rename reset purge prune import link unlink claim release cancel retry
		rollback trigger bind store rotate save push publish deprecate toggle upsert transfer apply kill
		abandon unblock replan swap decompose dispatch integrate seed bump init new select observe
		reconcile materialize spend score backtrack enrich escalate meet pause checkpoint handoff launch
		spawn subscribe unsubscribe announce iam broadcast message submit teardown bootstrap manage sync
		ingest scaffold snapshot ask answer decide think invoke logout auth trust feedback depends
		mark annotate comment commit tag label upload copy restore backup baseline reap drain open setup
		retype reassign op groom track unset patch retire revoke relocate waive`)

	getVerbs = wordSet(`get show inspect status info view brief context profile health where
		resolve report stats metrics history summary wip field schema coverage frontier why compare diff
		dashboard topology graph matrix parity latest blocking map order dependents impact implementors
		references definition symbols recall fetch policies load who owned owns consumed version help
		guide types rollup bom deps lifecycle advisor efficacy runs changelog materials consumers preview
		state by doc lineage`)

	readVerbs   = wordSet("read snippet output ref")
	listVerbs   = wordSet("list query backlog roster keys documents views entities candidates")
	searchVerbs = wordSet("search find scan")
	execVerbs   = wordSet(`bash run analyze exec execute compile build test validate check audit
		engineer parse derive gen transpile
		lint plan assess detect eval consult route generate render export compress dedup reindex index
		backfill digest discover preflight drift gc reflexion verify spec federate conformance pty async
		infra region container cloudrun shell batch serve tui web pack obsidian harden mine`)

	verbRules = buildVerbRules()

	// ReceiptTools lists kanban and context tools wrapped in receipts by ukar-core.
	ReceiptTools = map[string]bool{
		"cardtask_create": true, "cardtask_move": true, "cardtask_update": true,
		"cardtask_validate": true, "cardtask_decompose": true, "cardtask_integrate": true,
		"kanban_card-move": true, "kanban_card-assign": true, "kanban_card-assign-epic": true,
		"kanban_card-assign-sprint": true, "kanban_card-criteria-add": true, "kanban_card-criteria-meet": true,
		"kanban_card-field-set": true, "kanban_card-update": true, "kanban_card-depends-on": true,
		"kanban_card-array-op": true, "kanban_gate-pass": true, "kanban_gate-skip": true,
		"kanban_gate-fail": true, "kanban_sprint-activate": true, "kanban_sprint-close": true,
		"context_note-add": true,
	}

	// FileWriteReceiptTools lists file mutation tools wrapped in receipts by ukar-core.
	FileWriteReceiptTools = map[string]bool{
		"file_create": true, "file_edit-lines": true, "file_edit-symbol": true,
		"file_append-section": true, "file_write-section": true, "file_add-heading": true,
		"file_add-bullet": true, "file_delete": true, "file_move": true,
	}

	// RawTools lists tools whose results must never be cut or deduplicated.
	RawTools = map[string]bool{
		"agent_inbox-drain": true, "agent_inbox-status": true,
		"context_session-start": true, "context_session-list": true,
		"agent_think": true, "agent_spawn": true, "swarm_start": true,
		"swarm_status": true, "bootstrap": true, "system_bash-output": true,
		"system_bash": true, "rag_snippet": true, "ref_read": true, "context_compact-resume": true, "ontology_brief": true,
	}

	// RawPrefixes lists name prefixes that are never cut or deduplicated.
	RawPrefixes = []string{"handoff_", "pty_"}

	// Overrides pins classes for hot tools and names the verb rule reads wrong.
	Overrides = map[string]ToolClass{
		"episodic_precheck":             ClassGet,
		"episodic_quarantine-review":    ClassExec,
		"context_failed-attempt-record": ClassGet,
		"cardtask_get":                  ClassRead,
		"cardtask_list":           ClassList,
		"file_read":               ClassRead,
		"file_read-section":       ClassRead,
		"file_search":             ClassSearch,
		"file_info":               ClassGet,
		"rag_oracle-search":       ClassSearch,
		"domainmap_rag-search":    ClassSearch,
		"domainmap_query":         ClassSearch,
		"rag_search":              ClassSearch,
		"vault_read-section":      ClassRead,
		"kanban_card-get":         ClassGet,
		"kanban_card-list":        ClassList,
		"kanban_sprint-list":      ClassList,
		"kanban_next-step":        ClassGet,
		"kanban_next-work":        ClassGet,
		"reflexion":               ClassExec,
		"healthcheck":             ClassGet,
		"tool-advisor":            ClassGet,
		"bash-analyze":            ClassExec,
		"workspace_set-context":   ClassOther,
		"workspace_set-git-context": ClassOther,
		"workspace_tip-bulk-load": ClassOther,
		"icg_import-from-state":   ClassOther,
		"oracle_stale-resolve":    ClassOther,
		"azure-comment-resolve":   ClassOther,
		"deploy_reconcile-graph":  ClassOther,
		"doc_summarize":           ClassOther,
		"ddr_record":              ClassOther,
		"ddr_review":                     ClassOther,
		"formal-spec_proptest-scaffold":  ClassOther,
		"formal-spec_conformance-verify": ClassOther,
	}

	// IfHashTools lists read tools whose core answers carry a hash and honor if_hash.
	IfHashTools = map[string]bool{
		"file_read":         true,
		"file_read-section": true,
	}
)

func wordSet(s string) []string {
	return strings.Fields(s)
}

func buildVerbRules() map[string]ToolClass {
	m := make(map[string]ToolClass, 256)
	for _, v := range mutationVerbs {
		m[v] = ClassMutation
	}
	for _, v := range getVerbs {
		m[v] = ClassGet
	}
	for _, v := range readVerbs {
		m[v] = ClassRead
	}
	for _, v := range listVerbs {
		m[v] = ClassList
	}
	for _, v := range searchVerbs {
		m[v] = ClassSearch
	}
	for _, v := range execVerbs {
		m[v] = ClassExec
	}
	return m
}

// NormalizeToolName strips any mcp__<server>__ prefix and converts dots to underscores.
func NormalizeToolName(name string) string {
	stripped := mcpPrefixRE.ReplaceAllString(name, "")
	return strings.ReplaceAll(stripped, ".", "_")
}

// IsRawTool reports whether name belongs to the uncapped raw tool set.
func IsRawTool(name string) bool {
	n := NormalizeToolName(name)
	if RawTools[n] {
		return true
	}
	for _, p := range RawPrefixes {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

// ClassifyOrEmpty returns the class of name, or empty string if unclassified.
func ClassifyOrEmpty(name string) ToolClass {
	n := NormalizeToolName(name)
	if IsRawTool(n) {
		return ClassRaw
	}
	if ReceiptTools[n] || FileWriteReceiptTools[n] {
		return ClassMutation
	}
	if fixed, ok := Overrides[n]; ok {
		return fixed
	}
	parts := partSplitRE.Split(strings.ToLower(n), -1)
	for i := len(parts) - 1; i >= 0; i-- {
		p := parts[i]
		if p == "" {
			continue
		}
		if cls, ok := verbRules[p]; ok {
			if cls == ClassMutation {
				return ClassOther
			}
			return cls
		}
	}
	return ""
}

// Classify returns the class of name, defaulting to ClassOther when unknown.
func Classify(name string) ToolClass {
	if cls := ClassifyOrEmpty(name); cls != "" {
		return cls
	}
	return ClassOther
}

// BudgetOf returns the ClassBudget assigned to name.
func BudgetOf(name string) ClassBudget {
	return ClassBudgets[Classify(name)]
}

// SupportsIfHash reports whether name honors if_hash deduplication.
func SupportsIfHash(name string) bool {
	return IfHashTools[NormalizeToolName(name)]
}
