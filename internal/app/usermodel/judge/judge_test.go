package judge

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/usermodel"
)

type fakeInference struct {
	response string
	err      error
}

func (f *fakeInference) Complete(_ context.Context, _ inference.CompletionRequest) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return f.response, nil
}

func obs(claim string) usermodel.Observation {
	return usermodel.Observation{ID: claim, Topic: "t", Claim: claim, Type: usermodel.ObservationPreference}
}

func TestSynthesize_ParsesPlainJSON(t *testing.T) {
	llm := &fakeInference{response: `{"winner_index": 1, "confidence": 0.75}`}
	idx, conf, err := Synthesize(context.Background(), llm, []usermodel.Observation{obs("a"), obs("b")})
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if idx != 1 || conf != 0.75 {
		t.Fatalf("got idx=%d conf=%f, want idx=1 conf=0.75", idx, conf)
	}
}

func TestSynthesize_ParsesJSONWrappedInProse(t *testing.T) {
	llm := &fakeInference{response: "Sure thing! Here you go:\n```json\n{\"winner_index\": 0, \"confidence\": 0.5}\n```\nHope that helps."}
	idx, conf, err := Synthesize(context.Background(), llm, []usermodel.Observation{obs("a"), obs("b")})
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if idx != 0 || conf != 0.5 {
		t.Fatalf("got idx=%d conf=%f, want idx=0 conf=0.5", idx, conf)
	}
}

func TestSynthesize_SingleObservation_SkipsLLM(t *testing.T) {
	llm := &fakeInference{err: context.DeadlineExceeded} // would fail if called
	idx, conf, err := Synthesize(context.Background(), llm, []usermodel.Observation{
		{ID: "only", Confidence: 0.42},
	})
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if idx != 0 || conf != 0.42 {
		t.Fatalf("got idx=%d conf=%f, want idx=0 conf=0.42", idx, conf)
	}
}

func TestSynthesize_OutOfRangeIndex_IsError(t *testing.T) {
	llm := &fakeInference{response: `{"winner_index": 5, "confidence": 0.5}`}
	_, _, err := Synthesize(context.Background(), llm, []usermodel.Observation{obs("a"), obs("b")})
	if err == nil {
		t.Fatal("expected an error for an out-of-range winner_index")
	}
}

func TestSynthesize_UnparsableResponse_IsError(t *testing.T) {
	llm := &fakeInference{response: "not json at all"}
	_, _, err := Synthesize(context.Background(), llm, []usermodel.Observation{obs("a"), obs("b")})
	if err == nil {
		t.Fatal("expected an error for an unparsable model response")
	}
}
