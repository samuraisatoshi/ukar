
package vaultcompress

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/app/vaultops"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

type fakeLLM struct {
	responses []string // consumed in order, one per Complete call
	err       error
}

func (f *fakeLLM) Complete(_ context.Context, _ inference.CompletionRequest) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	if len(f.responses) == 0 {
		return "", errors.New("fakeLLM: no more responses queued")
	}
	r := f.responses[0]
	f.responses = f.responses[1:]
	return r, nil
}

func TestParseVerdict(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		wantErr bool
		want    JudgeVerdict
	}{
		{"plain JSON", `{"action":"keep","condensed":"","rationale":"ok"}`, false, JudgeVerdict{Action: "keep", Rationale: "ok"}},
		{"fenced JSON", "```json\n{\"action\":\"compress\",\"condensed\":\"x\",\"rationale\":\"y\"}\n```", false, JudgeVerdict{Action: "compress", Condensed: "x", Rationale: "y"}},
		{"invalid JSON", "not json at all", true, JudgeVerdict{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseVerdict(tt.raw)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Fatalf("parseVerdict() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestNarrativeJudge_Judge_Compress(t *testing.T) {
	llm := &fakeLLM{responses: []string{`{"action":"compress","condensed":"resumo","rationale":"sem perda"}`}}
	j := NewNarrativeJudge(llm)

	v, err := j.Judge(context.Background(), vaultops.NarrativeSection{Heading: "Decisão", Text: "texto longo"})
	if err != nil {
		t.Fatalf("Judge: %v", err)
	}
	if v.Action != "compress" || v.Condensed != "resumo" {
		t.Fatalf("v = %+v, want action=compress condensed=resumo", v)
	}
}

func TestNarrativeJudge_Judge_RetriesOnceThenSucceeds(t *testing.T) {
	llm := &fakeLLM{responses: []string{
		"garbage, not json",
		`{"action":"keep","condensed":"","rationale":"melhor manter"}`,
	}}
	j := NewNarrativeJudge(llm)

	v, err := j.Judge(context.Background(), vaultops.NarrativeSection{Heading: "Risco", Text: "texto"})
	if err != nil {
		t.Fatalf("Judge: %v", err)
	}
	if v.Action != "keep" || v.Rationale != "melhor manter" {
		t.Fatalf("v = %+v, want the retry's successful verdict", v)
	}
}

func TestNarrativeJudge_Judge_DefaultsToKeepAfterTwoInvalidResponses(t *testing.T) {
	llm := &fakeLLM{responses: []string{"garbage", "still garbage"}}
	j := NewNarrativeJudge(llm)

	v, err := j.Judge(context.Background(), vaultops.NarrativeSection{Heading: "Racional", Text: "texto"})
	if err != nil {
		t.Fatalf("Judge should never return an error, got: %v", err)
	}
	if v.Action != "keep" {
		t.Fatalf("v.Action = %q, want keep (safe default)", v.Action)
	}
}

func TestNarrativeJudge_Judge_CompressWithoutCondensedDefaultsToKeep(t *testing.T) {
	llm := &fakeLLM{responses: []string{`{"action":"compress","condensed":"","rationale":"oops"}`}}
	j := NewNarrativeJudge(llm)

	v, err := j.Judge(context.Background(), vaultops.NarrativeSection{Heading: "Decisão", Text: "texto"})
	if err != nil {
		t.Fatalf("Judge: %v", err)
	}
	if v.Action != "keep" {
		t.Fatalf("v.Action = %q, want keep when compress has no condensed text", v.Action)
	}
}

func TestNarrativeJudge_Judge_LLMErrorDefaultsToKeep(t *testing.T) {
	llm := &fakeLLM{err: errors.New("ollama unreachable")}
	j := NewNarrativeJudge(llm)

	v, err := j.Judge(context.Background(), vaultops.NarrativeSection{Heading: "Decisão", Text: "texto"})
	if err != nil {
		t.Fatalf("Judge should never return an error, got: %v", err)
	}
	if v.Action != "keep" {
		t.Fatalf("v.Action = %q, want keep on LLM error", v.Action)
	}
}

