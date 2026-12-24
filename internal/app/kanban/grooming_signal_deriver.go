package kbapp

import (
	"strings"

	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// nondeterministicKeywords are lowercase substrings that mark a card as touching
// a non-deterministic state space (concurrency, broker, distributed, state
// machine, protocol, consensus, ordering, timing). Detection is deterministic:
// a pure substring scan over card text + cardtask units/conditions (EP-078 W2).
// At grooming time the implementation does not exist yet, so "touches package X"
// is realised as keyword/tag presence in the card's declared scope.
var nondeterministicKeywords = []string{
	"concurren", "goroutine", "mutex", " race", "data race", "broker",
	"event bus", "event-bus", "distribut", "consensus", "replicat",
	"state machine", "state-machine", " fsm", "saga", "protocol",
	"ordering", "timing", "clock", "deadline", "pub/sub", "pubsub",
	"partition", "eventual consist",
}

// securityKeywords mark a postcondition as a security/data-integrity invariant
// for the invariant_count metric (counts toward TLA-required).
var securityKeywords = []string{
	"auth", "token", "secret", "crypto", "permission", "rbac", "pii",
	"credential", "signature", "sign ", "tamper", "replay", "opaqu",
	"idempot", "invariant",
}

// DeriveGroomingSignalInput builds the deterministic L0 input (EP-078 W2) from a
// card and its cardtasks. It performs no LLM call and reads no clock, so it is
// pure given its inputs — the property the truth table relies on.
func DeriveGroomingSignalInput(card kanban.Card, tasks []cardtaskdomain.CardTask) kanban.GroomingSignalInput {
	in := kanban.GroomingSignalInput{
		HasScopeDoc:   strings.TrimSpace(card.ScopeDoc) != "",
		CriteriaCount: len(card.Criteria),
	}

	invariants := 0
	for _, t := range tasks {
		c := t.Contract
		if taskContractComplete(c) {
			in.TaskContractComplete = true
		}
		invariants += len(c.InvariantsRef)
		for _, pc := range c.Postconditions {
			if containsAnySubstr(strings.ToLower(pc), securityKeywords) {
				invariants++
			}
		}
	}
	in.InvariantCount = invariants
	in.HasNondeterministicStateSpace = touchesNondeterministicDomain(card, tasks)
	return in
}

// taskContractComplete reports whether a TaskContract carries the structural
// minimum: a card summary, a named unit, and at least one postcondition.
func taskContractComplete(c cardtaskdomain.TaskContract) bool {
	return strings.TrimSpace(c.CardSummary) != "" &&
		strings.TrimSpace(c.Unit.Name) != "" &&
		len(c.Postconditions) >= 1
}

// touchesNondeterministicDomain scans the card's declared text (title +
// description + criteria) and its cardtask unit names / conditions for
// non-deterministic-domain keywords. Pure and deterministic.
func touchesNondeterministicDomain(card kanban.Card, tasks []cardtaskdomain.CardTask) bool {
	var sb strings.Builder
	sb.WriteString(card.Title)
	sb.WriteByte(' ')
	sb.WriteString(card.Description)
	for _, cr := range card.Criteria {
		sb.WriteByte(' ')
		sb.WriteString(cr.Description)
	}
	for _, t := range tasks {
		sb.WriteByte(' ')
		sb.WriteString(t.Contract.Unit.Name)
		for _, pc := range t.Contract.Postconditions {
			sb.WriteByte(' ')
			sb.WriteString(pc)
		}
		for _, pre := range t.Contract.Preconditions {
			sb.WriteByte(' ')
			sb.WriteString(pre)
		}
	}
	return containsAnySubstr(strings.ToLower(sb.String()), nondeterministicKeywords)
}

// containsAnySubstr reports whether haystack contains any of the needle
// substrings.
func containsAnySubstr(haystack string, needles []string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}
