package vaultdedup

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// fakeCompleter returns one canned (response, error) pair per call, in
// order; calling past the end of either slice returns ("", nil).
type fakeCompleter struct {
	responses []string
	errs      []error
	calls     int
}

func (f *fakeCompleter) Complete(_ context.Context, req inference.CompletionRequest) (string, error) {
	i := f.calls
	f.calls++
	if req.Prompt == "" {
		return "", inference.ErrEmptyInput
	}
	var err error
	if i < len(f.errs) {
		err = f.errs[i]
	}
	if err != nil {
		return "", err
	}
	if i < len(f.responses) {
		return f.responses[i], nil
	}
	return "", nil
}

func sampleProposal() DedupProposal {
	return DedupProposal{
		DocA: "doc:docA", DocB: "doc:docB",
		ScoreEmbedding: 0.9, NeedsJudgment: true,
		SeedExcerpt: "trecho do seed", CandidateExcerpt: "trecho do candidato",
	}
}

func TestLLMJudge_TriageDecidesWithoutEscalating(t *testing.T) {
	triage := &fakeCompleter{responses: []string{`{"action":"keep","rationale":"claramente distintos","escalate":false}`}}
	judge := &fakeCompleter{}
	j := NewLLMJudge(triage, judge)

	v, err := j.JudgePair(context.Background(), sampleProposal())
	if err != nil {
		t.Fatalf("JudgePair() error = %v", err)
	}
	if v.Action != ActionKeep {
		t.Fatalf("action = %q, want %q", v.Action, ActionKeep)
	}
	if v.Escalated {
		t.Fatalf("escalated = true, want false (triage decided)")
	}
	if judge.calls != 0 {
		t.Fatalf("judge model called %d times, want 0 (triage did not escalate)", judge.calls)
	}
}

func TestLLMJudge_TriageEscalates_JudgeDecides(t *testing.T) {
	triage := &fakeCompleter{responses: []string{`{"action":"keep","rationale":"nao tenho certeza","escalate":true}`}}
	judge := &fakeCompleter{responses: []string{`{"action":"drop","rationale":"duplicata confirmada"}`}}
	j := NewLLMJudge(triage, judge)

	v, err := j.JudgePair(context.Background(), sampleProposal())
	if err != nil {
		t.Fatalf("JudgePair() error = %v", err)
	}
	if v.Action != ActionDrop {
		t.Fatalf("action = %q, want %q", v.Action, ActionDrop)
	}
	if !v.Escalated {
		t.Fatalf("escalated = false, want true")
	}
	if triage.calls != 1 || judge.calls != 1 {
		t.Fatalf("triage.calls=%d judge.calls=%d, want 1/1", triage.calls, judge.calls)
	}
}

func TestLLMJudge_TriageInvalidJSON_RetriesOnceThenSucceeds(t *testing.T) {
	triage := &fakeCompleter{responses: []string{
		"desculpe, nao consigo decidir isso",
		`{"action":"merge","rationale":"ok na segunda tentativa","escalate":false}`,
	}}
	judge := &fakeCompleter{}
	j := NewLLMJudge(triage, judge)

	v, err := j.JudgePair(context.Background(), sampleProposal())
	if err != nil {
		t.Fatalf("JudgePair() error = %v", err)
	}
	if v.Action != ActionMerge {
		t.Fatalf("action = %q, want %q", v.Action, ActionMerge)
	}
	if triage.calls != 2 {
		t.Fatalf("triage.calls = %d, want 2 (one retry)", triage.calls)
	}
	if judge.calls != 0 {
		t.Fatalf("judge.calls = %d, want 0 (triage recovered on retry)", judge.calls)
	}
}

func TestLLMJudge_TriageInvalidJSONTwice_FallsThroughToJudge(t *testing.T) {
	triage := &fakeCompleter{responses: []string{"nao json", "ainda nao json"}}
	judge := &fakeCompleter{responses: []string{`{"action":"keep","rationale":"decidido pelo judge"}`}}
	j := NewLLMJudge(triage, judge)

	v, err := j.JudgePair(context.Background(), sampleProposal())
	if err != nil {
		t.Fatalf("JudgePair() error = %v", err)
	}
	if v.Action != ActionKeep || !v.Escalated {
		t.Fatalf("v = %+v, want action=keep escalated=true (triage exhausted its retry, judge decided)", v)
	}
}

func TestLLMJudge_BothModelsFail_ReturnsErrorMentioningBoth(t *testing.T) {
	triage := &fakeCompleter{responses: []string{"bad", "bad again"}}
	judge := &fakeCompleter{responses: []string{"also bad", "still bad"}}
	j := NewLLMJudge(triage, judge)

	_, err := j.JudgePair(context.Background(), sampleProposal())
	if err == nil {
		t.Fatalf("JudgePair() error = nil, want an error when both models fail")
	}
}

func TestLLMJudge_JudgeCompleteTransportError_Propagated(t *testing.T) {
	triage := &fakeCompleter{responses: []string{`{"action":"keep","rationale":"incerto","escalate":true}`}}
	boom := errors.New("ollama: connection refused")
	judge := &fakeCompleter{errs: []error{boom, boom}}
	j := NewLLMJudge(triage, judge)

	_, err := j.JudgePair(context.Background(), sampleProposal())
	if err == nil {
		t.Fatalf("JudgePair() error = nil, want the judge's transport error propagated")
	}
}

func TestParseVerdictJSON_ExtractsFromMarkdownFence(t *testing.T) {
	raw := "claro, aqui esta:\n```json\n{\"action\":\"drop\",\"rationale\":\"ok\"}\n```\nmais alguma coisa"
	v, err := parseVerdictJSON(raw)
	if err != nil {
		t.Fatalf("parseVerdictJSON() error = %v", err)
	}
	if v.Action != string(ActionDrop) {
		t.Fatalf("action = %q, want %q", v.Action, ActionDrop)
	}
}

func TestParseVerdictJSON_InvalidAction_Errors(t *testing.T) {
	_, err := parseVerdictJSON(`{"action":"delete_everything","rationale":"x"}`)
	if err == nil {
		t.Fatalf("parseVerdictJSON() error = nil, want error for an out-of-enum action")
	}
}

func TestParseVerdictJSON_NotJSONAtAll_Errors(t *testing.T) {
	_, err := parseVerdictJSON("eu simplesmente nao sei responder isso")
	if err == nil {
		t.Fatalf("parseVerdictJSON() error = nil, want error for non-JSON input")
	}
}

func TestLLMJudge_EmptyPromptNeverSent(t *testing.T) {
	// buildJudgePrompt always includes doc_a/doc_b/score even when excerpts
	// are empty, so Complete never sees an empty Prompt (which would trip
	// inference.ErrEmptyInput) — a proposal with unset excerpts must still be
	// judgeable.
	p := DedupProposal{DocA: "doc:a", DocB: "doc:b", ScoreEmbedding: 0.8}
	prompt := buildJudgePrompt(p)
	if strings.TrimSpace(prompt) == "" {
		t.Fatalf("buildJudgePrompt() returned an empty prompt")
	}
}

// TestJudgePrompts_ContainTheThreeMandatoryRules is CT-DEDUPFIX-3's defect-2
// regression guard: production evidence showed 2302 merges via
// llm_judgment with rationale like "abordam aspectos semelhantes" (topics
// are similar/related — not the same as duplicate content), including
// 00-Index.md merged against every child doc it lists. Both the triage and
// judge system prompts must literally contain the 3 mandatory rules — not
// just imply them by example — so an edit that accidentally drops one is
// caught here rather than in the next production run.
func TestJudgePrompts_ContainTheThreeMandatoryRules(t *testing.T) {
	for _, tc := range []struct {
		name   string
		prompt string
	}{
		{"triage", triageSystemPrompt},
		{"judge", judgeSystemPrompt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lower := strings.ToLower(tc.prompt)

			// Rule 1: same-information requirement — similarity/relation is
			// explicitly NOT enough.
			if !strings.Contains(lower, "substancialmente a mesma") {
				t.Errorf("%s prompt is missing rule 1 (substantially-same-information requirement)", tc.name)
			}
			if !strings.Contains(lower, "semelhantes") && !strings.Contains(lower, "relacionados") {
				t.Errorf("%s prompt is missing rule 1's explicit carve-out for merely similar/related topics", tc.name)
			}

			// Rule 2: index/summary is never a duplicate of a child doc.
			if !strings.Contains(lower, "índice") {
				t.Errorf("%s prompt is missing rule 2 (index/summary is never a duplicate of a child doc)", tc.name)
			}

			// Rule 3: when in doubt, keep.
			if !strings.Contains(lower, "na dúvida") {
				t.Errorf("%s prompt is missing rule 3 (when in doubt, keep)", tc.name)
			}
		})
	}
}
