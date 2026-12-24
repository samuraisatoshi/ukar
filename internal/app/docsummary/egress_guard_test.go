package docsummary

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

const guardBody = "TOP-SECRET-BODY"

func TestGuardWrapReaderRefusesSensitiveTarget(t *testing.T) {
	f := guardNewFixture(t)
	inner := &fakeReader{}

	_, err := f.guard.WrapReader(inner).Read(context.Background(), ".env")

	if !errors.Is(err, ds.ErrSensitiveSource) {
		t.Fatalf("want ErrSensitiveSource, got %v", err)
	}
	for _, want := range []string{"dotenv", ".env"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
	if len(inner.calls) != 0 {
		t.Errorf("inner reader was called for a sensitive target: %v", inner.calls)
	}
}

func TestGuardWrapReaderRefusesSensitiveResolvedPath(t *testing.T) {
	f := guardNewFixture(t)
	src, err := ds.NewSource("ref:doc:1", "keys/id.pem", ds.KindText, guardBody)
	if err != nil {
		t.Fatal(err)
	}
	inner := &fakeReader{sources: map[string]ds.Source{"ref:doc:1": src}}

	got, err := f.guard.WrapReader(inner).Read(context.Background(), "ref:doc:1")

	if !errors.Is(err, ds.ErrSensitiveSource) {
		t.Fatalf("want ErrSensitiveSource, got %v", err)
	}
	for _, want := range []string{"pem-key", "keys/id.pem", "ref:doc:1"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
	if strings.Contains(err.Error(), guardBody) {
		t.Errorf("error holds the text of the file: %q", err)
	}
	if got.Text() != "" {
		t.Errorf("a refused read returned text: %q", got.Text())
	}
	if len(inner.calls) != 1 {
		t.Errorf("want 1 inner read before the path check, got %v", inner.calls)
	}
}

func TestGuardWrapReaderPassesNormalSource(t *testing.T) {
	f := guardNewFixture(t)
	want := mustSource(t, "doc.md", "docs/doc.md", ds.KindMarkdown, 3)
	inner := &fakeReader{sources: map[string]ds.Source{"doc.md": want}}

	got, err := f.guard.WrapReader(inner).Read(context.Background(), "doc.md")

	if err != nil {
		t.Fatal(err)
	}
	if got.Ref() != want.Ref() || got.Path() != want.Path() || got.Kind() != want.Kind() ||
		got.Text() != want.Text() || got.Hash().String() != want.Hash().String() {
		t.Errorf("source changed: got %+v, want %+v", got, want)
	}
	if len(f.matcher.calls) != 2 || f.matcher.calls[0] != "doc.md" || f.matcher.calls[1] != "docs/doc.md" {
		t.Errorf("want the target and then the path checked, got %v", f.matcher.calls)
	}
}

func TestGuardWrapReaderKeepsInnerError(t *testing.T) {
	f := guardNewFixture(t)

	_, err := f.guard.WrapReader(&fakeReader{}).Read(context.Background(), "missing.md")

	if !errors.Is(err, ds.ErrSourceNotFound) {
		t.Fatalf("want ErrSourceNotFound, got %v", err)
	}
}

func TestGuardWrapModelMasksPrompt(t *testing.T) {
	f := guardNewFixture(t)
	inner := &guardModel{name: "local-m", out: "answer"}

	out, err := f.guard.WrapModel(inner).Generate(context.Background(), guardRequest(t, "local-m", "sys", "use key "+guardSecret+" now"))

	if err != nil {
		t.Fatal(err)
	}
	if out != "answer" {
		t.Errorf("want the inner answer, got %q", out)
	}
	if len(inner.got) != 1 {
		t.Fatalf("want 1 model call, got %d", len(inner.got))
	}
	if p := inner.got[0].Prompt(); p != "use key [MASKED] now" || strings.Contains(p, guardSecret) {
		t.Errorf("prompt is not masked: %q", p)
	}
}

func TestGuardWrapModelMasksSystem(t *testing.T) {
	f := guardNewFixture(t)
	inner := &guardModel{name: "local-m"}

	_, err := f.guard.WrapModel(inner).Generate(context.Background(), guardRequest(t, "local-m", "rule "+guardSecret, "plain prompt"))

	if err != nil {
		t.Fatal(err)
	}
	if s := inner.got[0].System(); s != "rule [MASKED]" || strings.Contains(s, guardSecret) {
		t.Errorf("system text is not masked: %q", s)
	}
	if p := inner.got[0].Prompt(); p != "plain prompt" {
		t.Errorf("prompt changed without a secret: %q", p)
	}
}

func TestGuardWrapModelCloudDenied(t *testing.T) {
	f := guardNewFixture(t)
	f.policy.err = fmt.Errorf("%w: cloud models are off", ds.ErrEgressDenied)
	inner := &guardModel{name: "gpt-cloud"}

	_, err := f.guard.WrapModel(inner).Generate(context.Background(), guardRequest(t, "gpt-cloud", "sys", "prompt"))

	if !errors.Is(err, ds.ErrEgressDenied) {
		t.Fatalf("want ErrEgressDenied, got %v", err)
	}
	if !strings.Contains(err.Error(), "gpt-cloud") {
		t.Errorf("error does not name the model: %q", err)
	}
	if len(inner.got) != 0 {
		t.Errorf("inner model was called after a denial: %d calls", len(inner.got))
	}
	if len(f.masker.calls) != 0 {
		t.Errorf("masker ran after a denial: %v", f.masker.calls)
	}
}

func TestGuardWrapModelCloudAllowed(t *testing.T) {
	f := guardNewFixture(t)
	inner := &guardModel{name: "gpt-cloud", out: "ok"}

	_, err := f.guard.WrapModel(inner).Generate(context.Background(), guardRequest(t, "gpt-cloud", "sys", "key "+guardSecret))

	if err != nil {
		t.Fatal(err)
	}
	if len(f.policy.calls) != 1 || f.policy.calls[0] != "gpt-cloud" {
		t.Errorf("want the policy asked once for gpt-cloud, got %v", f.policy.calls)
	}
	if len(inner.got) != 1 || inner.got[0].Prompt() != "key [MASKED]" || inner.got[0].Model() != "gpt-cloud" {
		t.Errorf("want 1 call with the masked prompt, got %+v", inner.got)
	}
}

func TestGuardWrapModelForwardsParametersAndName(t *testing.T) {
	f := guardNewFixture(t)
	inner := &guardModel{name: "local-m"}
	wrapped := f.guard.WrapModel(inner)
	req, err := ds.NewModelRequest("local-m", "sys", "prompt", 512, 0.7, 42)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := wrapped.Generate(context.Background(), req); err != nil {
		t.Fatal(err)
	}

	got := inner.got[0]
	if got.Model() != "local-m" || got.MaxTokens() != 512 || got.Temperature() != 0.7 || got.Seed() != 42 {
		t.Errorf("parameters changed: %+v", got)
	}
	if wrapped.Name() != "local-m" {
		t.Errorf("want the inner name, got %q", wrapped.Name())
	}
}

func TestGuardWrapModelKeepsInnerError(t *testing.T) {
	f := guardNewFixture(t)
	inner := &guardModel{name: "local-m", err: fmt.Errorf("%w: local-m is down", ds.ErrModelFailed)}

	_, err := f.guard.WrapModel(inner).Generate(context.Background(), guardRequest(t, "local-m", "sys", "prompt"))

	if !errors.Is(err, ds.ErrModelFailed) {
		t.Fatalf("want ErrModelFailed, got %v", err)
	}
}

func TestGuardWrapModelRejectsEmptyMaskedPrompt(t *testing.T) {
	f := guardNewFixture(t)
	f.masker.empty = true
	inner := &guardModel{name: "local-m"}

	_, err := f.guard.WrapModel(inner).Generate(context.Background(), guardRequest(t, "local-m", "sys", "prompt"))

	if !errors.Is(err, ds.ErrInvalid) || !strings.Contains(err.Error(), "local-m") {
		t.Fatalf("want ErrInvalid that names the model, got %v", err)
	}
	if len(inner.got) != 0 {
		t.Errorf("inner model was called with a bad request")
	}
}

func TestGuardWrappersRejectNilInner(t *testing.T) {
	f := guardNewFixture(t)

	_, errRead := f.guard.WrapReader(nil).Read(context.Background(), "doc.md")
	model := f.guard.WrapModel(nil)
	_, errGen := model.Generate(context.Background(), guardRequest(t, "local-m", "sys", "prompt"))

	if !errors.Is(errRead, ds.ErrInvalid) || !errors.Is(errGen, ds.ErrInvalid) {
		t.Fatalf("want ErrInvalid twice, got %v and %v", errRead, errGen)
	}
	if model.Name() != "" {
		t.Errorf("a nil inner model has no name, got %q", model.Name())
	}
}

func TestGuardZeroValueFailsWithoutPanic(t *testing.T) {
	zero := &EgressGuard{}
	var nilGuard *EgressGuard

	for name, g := range map[string]*EgressGuard{"zero": zero, "nil": nilGuard} {
		_, errRead := g.WrapReader(&fakeReader{}).Read(context.Background(), "doc.md")
		_, errGen := g.WrapModel(&guardModel{}).Generate(context.Background(), guardRequest(t, "local-m", "sys", "prompt"))
		if !errors.Is(errRead, ds.ErrInvalid) || !errors.Is(errGen, ds.ErrInvalid) {
			t.Errorf("%s guard: want ErrInvalid twice, got %v and %v", name, errRead, errGen)
		}
	}
}

func TestNewEgressGuardRejectsNilPort(t *testing.T) {
	m, s, p := &guardMatcher{}, &guardMasker{}, &guardPolicy{}
	tests := []struct {
		name  string
		build func() (*EgressGuard, error)
		port  string
	}{
		{"matcher", func() (*EgressGuard, error) { return NewEgressGuard(nil, s, p) }, "matcher"},
		{"masker", func() (*EgressGuard, error) { return NewEgressGuard(m, nil, p) }, "masker"},
		{"policy", func() (*EgressGuard, error) { return NewEgressGuard(m, s, nil) }, "policy"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			g, err := tc.build()
			if g != nil || !errors.Is(err, ds.ErrInvalid) || !strings.Contains(err.Error(), tc.port) {
				t.Fatalf("want nil guard and ErrInvalid that names %s, got %v and %v", tc.port, g, err)
			}
		})
	}
	if g, err := NewEgressGuard(m, s, p); err != nil || g == nil {
		t.Fatalf("three ports must build a guard, got %v and %v", g, err)
	}
}
