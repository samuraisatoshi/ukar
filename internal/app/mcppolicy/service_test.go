package mcppolicy_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	app "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	domain "github.com/samuraisatoshi/ukar/internal/domain/mcppolicy"
)

type fakeRefs struct {
	mu      sync.Mutex
	puts    []string
	failErr error
}

func (f *fakeRefs) Put(_ context.Context, _, _, text string) (string, error) {
	if f.failErr != nil {
		return "", f.failErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.puts = append(f.puts, text)
	return fmt.Sprintf("ref:art:%d", len(f.puts)), nil
}

type fakeEpoch struct {
	mu  sync.Mutex
	val int
}

func (e *fakeEpoch) Read(_ string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.val
}

type fakeTelemetry struct {
	mu     sync.Mutex
	events []domain.TelemetryEvent
	errs   []string
}

func (t *fakeTelemetry) Write(e domain.TelemetryEvent) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.events = append(t.events, e)
}

func (t *fakeTelemetry) LogError(_, _, text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.errs = append(t.errs, text)
}

func TestServiceFormatInjectionAndFreshStrip(t *testing.T) {
	svc := app.NewService(app.Options{Setting: domain.SettingAuto})
	if svc.EffectiveProfile() != domain.ProfileLean {
		t.Fatalf("auto must resolve to lean, got %q", svc.EffectiveProfile())
	}

	var gotBody map[string]any
	svc.Run(context.Background(), app.Request{
		Tool:        "cardtask.move",
		WorkspaceID: "ukar",
		SessionID:   "s1",
		Body:        map[string]any{"id": "CT-1", "to": "doing", "fresh": true},
	}, func(_ context.Context, body map[string]any) app.ExecResult {
		gotBody = body
		return app.ExecResult{Value: map[string]any{"ok": true, "id": "CT-1"}}
	})
	if gotBody["format"] != "receipt" {
		t.Fatalf("expected format=receipt, got %+v", gotBody)
	}
	if _, exists := gotBody["fresh"]; exists {
		t.Fatalf("proxy-only key fresh must be stripped: %+v", gotBody)
	}

	// kanban_card-get is format-compatible even if it owns format.
	svc.Run(context.Background(), app.Request{
		Tool:      "kanban.card-get",
		SessionID: "s1",
		Body:      map[string]any{"id": "CD-1"},
		OwnKeys:   map[string]bool{"format": true},
	}, func(_ context.Context, body map[string]any) app.ExecResult {
		gotBody = body
		return app.ExecResult{Value: map[string]any{"id": "CD-1"}}
	})
	if gotBody["format"] != "brief" {
		t.Fatalf("expected format=brief for kanban_card-get, got %+v", gotBody)
	}

	// Other tools that own format keep caller intent (no injection).
	svc.Run(context.Background(), app.Request{
		Tool:      "custom.export-doc",
		SessionID: "s1",
		Body:      map[string]any{"path": "a.md"},
		OwnKeys:   map[string]bool{"format": true},
	}, func(_ context.Context, body map[string]any) app.ExecResult {
		gotBody = body
		return app.ExecResult{Value: map[string]any{"ok": true}}
	})
	if _, exists := gotBody["format"]; exists {
		t.Fatalf("must not inject format when tool owns format: %+v", gotBody)
	}
}

func TestServiceIfHashDedupeAndEpochInvalidation(t *testing.T) {
	ep := &fakeEpoch{val: 1}
	svc := app.NewService(app.Options{Setting: domain.SettingLean, Epochs: ep})

	// First read records hash.
	svc.Run(context.Background(), app.Request{
		Tool:      "file.read",
		SessionID: "s1",
		Body:      map[string]any{"path": "a.go"},
	}, func(_ context.Context, _ map[string]any) app.ExecResult {
		return app.ExecResult{Value: map[string]any{"hash": "sha-1", "content": "pkg"}}
	})

	// Second read injects if_hash and returns verified stub on unchanged.
	var seenIfHash any
	res2 := svc.Run(context.Background(), app.Request{
		Tool:      "file.read",
		SessionID: "s1",
		Body:      map[string]any{"path": "a.go"},
	}, func(_ context.Context, body map[string]any) app.ExecResult {
		seenIfHash = body["if_hash"]
		return app.ExecResult{Value: map[string]any{"unchanged": true}}
	})
	if seenIfHash != "sha-1" || !res2.Deduped {
		t.Fatalf("expected dedupe hit with if_hash=sha-1, got if_hash=%v deduped=%v", seenIfHash, res2.Deduped)
	}

	// fresh=true skips if_hash injection.
	seenIfHash = nil
	svc.Run(context.Background(), app.Request{
		Tool:      "file.read",
		SessionID: "s1",
		Body:      map[string]any{"path": "a.go", "fresh": true},
	}, func(_ context.Context, body map[string]any) app.ExecResult {
		seenIfHash = body["if_hash"]
		return app.ExecResult{Value: map[string]any{"hash": "sha-2", "content": "new"}}
	})
	if seenIfHash != nil {
		t.Fatalf("fresh=true must skip if_hash, got %v", seenIfHash)
	}

	// Epoch bump invalidates previous entry.
	ep.mu.Lock()
	ep.val = 2
	ep.mu.Unlock()
	seenIfHash = nil
	svc.Run(context.Background(), app.Request{
		Tool:      "file.read",
		SessionID: "s1",
		Body:      map[string]any{"path": "a.go"},
	}, func(_ context.Context, body map[string]any) app.ExecResult {
		seenIfHash = body["if_hash"]
		return app.ExecResult{Value: map[string]any{"hash": "sha-3", "content": "v3"}}
	})
	if seenIfHash != nil {
		t.Fatalf("epoch change must skip if_hash, got %v", seenIfHash)
	}
}

func TestServiceRefCappingFailOpenAndErrorCap(t *testing.T) {
	refs := &fakeRefs{}
	tel := &fakeTelemetry{}
	svc := app.NewService(app.Options{Setting: domain.SettingLean, Refs: refs, Telemetry: tel})

	rows := make([]any, 50)
	for i := range rows {
		rows[i] = map[string]any{"id": fmt.Sprintf("r-%d", i), "text": "hello world"}
	}
	res := svc.Run(context.Background(), app.Request{
		Tool:        "kanban.card-list",
		WorkspaceID: "ukar",
		SessionID:   "s2",
		Body:        map[string]any{},
	}, func(_ context.Context, _ map[string]any) app.ExecResult {
		return app.ExecResult{Value: map[string]any{"items": rows}}
	})
	if !res.Truncated || res.RefFailed || len(refs.puts) != 1 {
		t.Fatalf("expected truncated result with 1 ref put: %+v puts=%d", res, len(refs.puts))
	}

	// Oversized error text gets capped behind ref.
	errRes := svc.Run(context.Background(), app.Request{
		Tool:        "kanban.card-get",
		WorkspaceID: "ukar",
		SessionID:   "s2",
		Body:        map[string]any{"id": "CD-1"},
	}, func(_ context.Context, _ map[string]any) app.ExecResult {
		return app.ExecResult{IsError: true, ErrorText: strings.Repeat("boom ", 800)}
	})
	if !errRes.IsError || !errRes.Truncated || !strings.Contains(errRes.ErrorText, "ref:art:2") {
		t.Fatalf("expected capped error with ref:art:2, got %+v", errRes)
	}

	// Fail-open when RefPutter returns an error.
	var warned string
	failSvc := app.NewService(app.Options{
		Setting: domain.SettingLean,
		Refs:    &fakeRefs{failErr: errors.New("disk full")},
		Warn:    func(line string) { warned = line },
	})
	rawPayload := map[string]any{"items": rows}
	failRes := failSvc.Run(context.Background(), app.Request{
		Tool:      "kanban.card-list",
		SessionID: "s3",
		Body:      map[string]any{},
	}, func(_ context.Context, _ map[string]any) app.ExecResult {
		return app.ExecResult{Value: rawPayload}
	})
	if failRes.Truncated || !failRes.RefFailed || !strings.Contains(warned, "disk full") {
		t.Fatalf("expected fail-open unchanged result: res=%+v warned=%q", failRes, warned)
	}

	// Off and legacy pass through unchanged.
	offSvc := app.NewService(app.Options{Setting: domain.SettingOff})
	offRes := offSvc.Run(context.Background(), app.Request{Tool: "kanban.card-list", Body: map[string]any{}}, func(_ context.Context, b map[string]any) app.ExecResult {
		if _, hasFmt := b["format"]; hasFmt {
			t.Fatal("off profile must not inject format")
		}
		return app.ExecResult{Value: rawPayload}
	})
	if offRes.Truncated {
		t.Fatal("off profile must not truncate")
	}

	legacySvc := app.NewService(app.Options{Setting: domain.SettingLegacy})
	legRes := legacySvc.Run(context.Background(), app.Request{Tool: "kanban.card-list", Body: map[string]any{}}, func(_ context.Context, b map[string]any) app.ExecResult {
		if _, hasFmt := b["format"]; hasFmt {
			t.Fatal("legacy profile must not inject format")
		}
		return app.ExecResult{Value: rawPayload}
	})
	if legRes.Truncated {
		t.Fatal("legacy profile must not truncate")
	}
}

func TestServiceConcurrentSafety(t *testing.T) {
	refs := &fakeRefs{}
	svc := app.NewService(app.Options{Setting: domain.SettingLean, Refs: refs})
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				svc.Run(context.Background(), app.Request{
					Tool:        "file.read",
					WorkspaceID: "ukar",
					SessionID:   fmt.Sprintf("sess-%d", id%3),
					Body:        map[string]any{"path": fmt.Sprintf("f-%d.go", i%4)},
				}, func(_ context.Context, _ map[string]any) app.ExecResult {
					return app.ExecResult{Value: map[string]any{"hash": "h1", "content": "ok"}}
				})
			}
		}(g)
	}
	wg.Wait()
}
