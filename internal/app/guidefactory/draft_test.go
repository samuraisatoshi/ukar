package guidefactory

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// fakeLLM is a test double for inference.LocalInference that records the
// last request it received and never touches a real backend.
type fakeLLM struct {
	t          *testing.T
	response   string
	err        error
	called     bool
	lastReq    inference.CompletionRequest
	failOnCall bool
}

func (f *fakeLLM) Complete(ctx context.Context, req inference.CompletionRequest) (string, error) {
	f.called = true
	f.lastReq = req
	if f.failOnCall {
		f.t.Fatal("llm.Complete must not be called")
	}
	if f.err != nil {
		return "", f.err
	}
	return f.response, nil
}

func groundedBundle() GroundingBundle {
	return GroundingBundle{
		ToolName: "oracle.consult",
		GoSource: "func handleOracleConsult(w http.ResponseWriter, r *http.Request) { /* real handler */ }",
		GoFile:   "internal/infra/httpapi/oracle_consult.go",
		TSSource: `server.registerTool("oracle.consult", { ... })`,
		TSFile:   "ukar-mcp/src/tools/rag_oracle.ts",
		Found:    true,
	}
}

func TestGenerate_NoGrounding_ReturnsErrWithoutCallingLLM(t *testing.T) {
	llm := &fakeLLM{t: t, failOnCall: true}
	gen := NewDraftGenerator(llm, "gpt-oss:120b-cloud")

	bundle := GroundingBundle{ToolName: "tool.sem.grounding", Found: false}
	_, err := gen.Generate(context.Background(), bundle)

	if !errors.Is(err, ErrNoGrounding) {
		t.Fatalf("Generate: err = %v, want ErrNoGrounding", err)
	}
	if llm.called {
		t.Fatal("Generate: llm.Complete was called despite Found=false")
	}
}

func TestGenerate_PromptContainsSourceAndProvenance(t *testing.T) {
	bundle := groundedBundle()
	llm := &fakeLLM{t: t, response: "# draft"}
	gen := NewDraftGenerator(llm, "gpt-oss:120b-cloud")

	if _, err := gen.Generate(context.Background(), bundle); err != nil {
		t.Fatalf("Generate: unexpected error: %v", err)
	}
	if !llm.called {
		t.Fatal("Generate: llm.Complete was not called")
	}

	prompt := llm.lastReq.Prompt
	for _, want := range []string{bundle.GoSource, bundle.GoFile, bundle.TSSource, bundle.TSFile, bundle.ToolName} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt)
		}
	}
	if llm.lastReq.System == "" {
		t.Error("CompletionRequest.System is empty, want canonical-format instructions")
	}
}

func TestGenerate_ReturnsDraftWithCorrectFields(t *testing.T) {
	bundle := groundedBundle()
	const wantMarkdown = "title: \"oracle.consult\"\n\n## oracle-consult\nconte\u00fado gerado"
	llm := &fakeLLM{t: t, response: wantMarkdown}
	gen := NewDraftGenerator(llm, "gpt-oss:120b-cloud")

	draft, err := gen.Generate(context.Background(), bundle)
	if err != nil {
		t.Fatalf("Generate: unexpected error: %v", err)
	}

	if draft.Markdown != wantMarkdown {
		t.Errorf("Markdown = %q, want exactly %q (no post-processing)", draft.Markdown, wantMarkdown)
	}
	if draft.ToolName != bundle.ToolName {
		t.Errorf("ToolName = %q, want %q", draft.ToolName, bundle.ToolName)
	}
	if draft.GoFile != bundle.GoFile {
		t.Errorf("GoFile = %q, want %q", draft.GoFile, bundle.GoFile)
	}
	if draft.TSFile != bundle.TSFile {
		t.Errorf("TSFile = %q, want %q", draft.TSFile, bundle.TSFile)
	}
	if draft.Model != "gpt-oss:120b-cloud" {
		t.Errorf("Model = %q, want %q", draft.Model, "gpt-oss:120b-cloud")
	}
}

func TestGenerate_LLMError_Propagates(t *testing.T) {
	bundle := groundedBundle()
	wantErr := errors.New("ollama: cloud indispon\u00edvel")
	llm := &fakeLLM{t: t, err: wantErr}
	gen := NewDraftGenerator(llm, "gpt-oss:120b-cloud")

	_, err := gen.Generate(context.Background(), bundle)
	if err == nil {
		t.Fatal("Generate: expected error, got nil")
	}
	if !errors.Is(err, wantErr) {
		t.Errorf("Generate: err = %v, want wrapped %v", err, wantErr)
	}
	if !strings.Contains(err.Error(), bundle.ToolName) {
		t.Errorf("Generate: err = %v, want context mentioning tool name %q", err, bundle.ToolName)
	}
}
