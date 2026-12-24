package kbapp_test

import (
	"context"
	"strings"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

type recordingInference struct {
	reply      string
	lastPrompt string
	lastModel  string
}

func (r *recordingInference) Complete(_ context.Context, req inference.CompletionRequest) (string, error) {
	r.lastPrompt = req.Prompt
	r.lastModel = req.Model
	return r.reply, nil
}

func TestAntagonist_CrossVendorAndBlindPromptAndTOCTOU(t *testing.T) {
	mag := &recordingInference{reply: `{"refuted":false,"findings":[],"confidence":0.92}`}
	oll := &recordingInference{reply: `{"refuted":false,"findings":[],"confidence":0.88}`}
	ant := &recordingInference{reply: `{"refuted":false,"findings":[],"confidence":0.95}`}

	svc := kbapp.NewMultiProviderAntagonistService(
		kbapp.AntagonistBackend{Vendor: kbapp.VendorMagnitude, Inference: mag},
		kbapp.AntagonistBackend{Vendor: kbapp.VendorOllama, Inference: oll},
		kbapp.AntagonistBackend{Vendor: kbapp.VendorAnthropic, Model: kbapp.AntagonistModel, Inference: ant},
	)

	req := kbapp.AntagonistRequest{
		ProblemContext:     "Isolate vaults per workspace.",
		ResolutionPremise:  "Every request resolves its own vault root.",
		ProducedResolution: "diff --git a/x.go b/x.go\n+resolve(ws)",
	}

	// Grok author -> Magnitude judge (first distinct vendor), blind prompt excludes author_vendor.
	v := svc.ChallengeWithOptions(context.Background(), req, kbapp.ChallengeOptions{AuthorVendor: "grok"})
	if !v.Cleared() || v.JudgeVendor != string(kbapp.VendorMagnitude) {
		t.Fatalf("expected Magnitude clearance, got %+v", v)
	}
	if strings.Contains(strings.ToLower(mag.lastPrompt), "grok") {
		t.Fatalf("author_vendor leaked into blind prompt: %s", mag.lastPrompt)
	}
	// TOCTOU check (INV-NO-ANTAGONIST-TOCTOU): original passes, modified fails.
	if !v.ClearedForArtifact(req.ProducedResolution) {
		t.Fatal("expected ClearedForArtifact true for identical artifact")
	}
	if v.ClearedForArtifact(req.ProducedResolution + "\n+sneakyEdit()") {
		t.Fatal("expected ClearedForArtifact false after artifact mutation")
	}

	// Magnitude author -> skips Magnitude, picks Ollama.
	v2 := svc.ChallengeWithOptions(context.Background(), req, kbapp.ChallengeOptions{AuthorVendor: "magnitude"})
	if !v2.Cleared() || v2.JudgeVendor != string(kbapp.VendorOllama) {
		t.Fatalf("expected Ollama clearance for Magnitude author, got %+v", v2)
	}

	// Single-vendor pool matching author -> fail-closed indeterminate (never self-judge).
	sameOnly := kbapp.NewMultiProviderAntagonistService(
		kbapp.AntagonistBackend{Vendor: kbapp.VendorMagnitude, Inference: mag},
	)
	v3 := sameOnly.ChallengeWithOptions(context.Background(), req, kbapp.ChallengeOptions{AuthorVendor: "magnitude"})
	if !v3.IsIndeterminate() || v3.Cleared() {
		t.Fatalf("same-vendor only pool must fail closed as indeterminate, got %+v", v3)
	}
}
