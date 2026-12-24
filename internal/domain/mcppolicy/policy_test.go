package mcppolicy_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/mcppolicy"
)

func TestClassifyAndBudgets(t *testing.T) {
	cases := []struct {
		name string
		want mcppolicy.ToolClass
	}{
		{"mcp__ukar-kanban__cardtask_move", mcppolicy.ClassMutation},
		{"file.edit-lines", mcppolicy.ClassMutation},
		{"file.read", mcppolicy.ClassRead},
		{"file.read-section", mcppolicy.ClassRead},
		{"file.search", mcppolicy.ClassSearch},
		{"domainmap.rag-search", mcppolicy.ClassSearch},
		{"kanban.card-get", mcppolicy.ClassGet},
		{"kanban.card-list", mcppolicy.ClassList},
		{"handoff.resume-latest", mcppolicy.ClassRaw},
		{"pty.session-read", mcppolicy.ClassRaw},
		{"ref.read", mcppolicy.ClassRaw},
		{"system.bash", mcppolicy.ClassRaw},
		{"doc.summarize", mcppolicy.ClassOther},
		{"healthcheck", mcppolicy.ClassGet},
		{"custom.audit", mcppolicy.ClassExec},
		{"totally_unknown_xyz", mcppolicy.ClassOther},
	}
	for _, tc := range cases {
		if got := mcppolicy.Classify(tc.name); got != tc.want {
			t.Errorf("Classify(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
	if !mcppolicy.SupportsIfHash("file.read") || !mcppolicy.SupportsIfHash("file_read-section") {
		t.Fatal("expected file.read and file.read-section to support if_hash")
	}
	if mcppolicy.SupportsIfHash("kanban.card-get") {
		t.Fatal("kanban.card-get must not support if_hash")
	}
}

func TestTokensCanonicalAndErrorLike(t *testing.T) {
	a := mcppolicy.CanonicalJSON(map[string]any{"b": 1, "a": map[string]any{"z": true, "y": "ok"}})
	want := `{"a":{"y":"ok","z":true},"b":1}`
	if a != want {
		t.Fatalf("CanonicalJSON = %s, want %s", a, want)
	}
	if !mcppolicy.IsErrorLike(map[string]any{"error": "boom"}) {
		t.Fatal("expected error string to be error-like")
	}
	if !mcppolicy.IsErrorLike(map[string]any{"ok": false}) {
		t.Fatal("expected ok=false to be error-like")
	}
	if !mcppolicy.IsErrorLike(map[string]any{"blocked": true}) {
		t.Fatal("expected blocked=true to be error-like")
	}
	if !mcppolicy.IsErrorLike(map[string]any{"violations": []any{"v1"}}) {
		t.Fatal("expected non-empty violations to be error-like")
	}
	if mcppolicy.IsErrorLike(map[string]any{"ok": true, "violations": []any{}}) {
		t.Fatal("expected ok=true with empty violations not to be error-like")
	}
	// Ellipsis U+2026 counts as 1 UTF-16 code unit, matching JS string.length.
	if got := mcppolicy.TokensOf("……"); got != 1 {
		t.Fatalf("TokensOf ellipsis = %d, want 1", got)
	}
}

func TestCapResultModes(t *testing.T) {
	t.Run("list rows capped with cursor for hot tool", func(t *testing.T) {
		rows := make([]any, 40)
		for i := range rows {
			rows[i] = map[string]any{"id": fmt.Sprintf("item-%d", i), "title": "short"}
		}
		in := map[string]any{"items": rows}
		out := mcppolicy.CapResult(in, mcppolicy.CapOptions{Class: mcppolicy.ClassList, Ref: "ref:art:1", Hot: true})
		if !out.Truncated {
			t.Fatal("expected truncation")
		}
		m := out.Value.(map[string]any)
		if m["items_total"] != 40 || m["items_shown"] != 25 || m["ref"] != "ref:art:1" {
			t.Fatalf("unexpected capped metadata: %+v", m)
		}
		if !strings.Contains(m["how"].(string), "cursor=25") {
			t.Fatalf("expected cursor=25 hint, got %q", m["how"])
		}
	})

	t.Run("read lines capped with limit override", func(t *testing.T) {
		lines := make([]string, 250)
		for i := range lines {
			lines[i] = fmt.Sprintf("line %d", i)
		}
		in := map[string]any{"content": strings.Join(lines, "\n")}
		out := mcppolicy.CapResult(in, mcppolicy.CapOptions{Class: mcppolicy.ClassRead, Ref: "ref:art:2", Hot: true})
		if !out.Truncated {
			t.Fatal("expected truncation")
		}
		m := out.Value.(map[string]any)
		if !strings.Contains(m["content"].(string), "…[cut:") {
			t.Fatalf("expected cut marker in content")
		}
		if !strings.Contains(m["how"].(string), "cursor=120") {
			t.Fatalf("expected cursor=120 hint, got %q", m["how"])
		}

		outExpanded := mcppolicy.CapResult(in, mcppolicy.CapOptions{Class: mcppolicy.ClassRead, Ref: "ref:art:2", LimitLines: 300})
		if outExpanded.Truncated {
			t.Fatal("expected no truncation when LimitLines exceeds content length")
		}
	})

	t.Run("full and raw bypass capping", func(t *testing.T) {
		big := map[string]any{"text": strings.Repeat("abcdef", 2000)}
		if mcppolicy.CapResult(big, mcppolicy.CapOptions{Class: mcppolicy.ClassGet, Full: true, Ref: "ref:x"}).Truncated {
			t.Fatal("full=true must not cap")
		}
		if mcppolicy.CapResult(big, mcppolicy.CapOptions{Class: mcppolicy.ClassRaw, Ref: "ref:x"}).Truncated {
			t.Fatal("raw class must not cap")
		}
	})

	t.Run("error-like capped at ErrorTokens and CapErrorText", func(t *testing.T) {
		errObj := map[string]any{"error": strings.Repeat("failure detail ", 200)}
		out := mcppolicy.CapResult(errObj, mcppolicy.CapOptions{Class: mcppolicy.ClassGet, Ref: "ref:err:1"})
		if !out.Truncated {
			t.Fatal("expected oversized error-like object to cap")
		}
		if got := mcppolicy.TokensOf(out.Value); got > mcppolicy.ErrorTokens {
			t.Fatalf("capped error tokens = %d > %d", got, mcppolicy.ErrorTokens)
		}
		longErr := strings.Repeat("x", 3000)
		if !mcppolicy.ErrorTooLong(longErr) {
			t.Fatal("expected ErrorTooLong=true")
		}
		capped, cut := mcppolicy.CapErrorText(longErr, "ref:err:2", mcppolicy.ErrorTokens)
		if !cut || !strings.Contains(capped, "ref:err:2") {
			t.Fatalf("unexpected CapErrorText: cut=%v text=%q", cut, capped)
		}
	})

	t.Run("envelope fallback enforces hard cap", func(t *testing.T) {
		env := mcppolicy.Envelope(strings.Repeat("z", 5000), 60, 1250, "ref:art:env")
		if env["truncated"] != true || env["ref"] != "ref:art:env" {
			t.Fatalf("unexpected envelope: %+v", env)
		}
		if got := mcppolicy.TokensOf(env); got > 60 {
			t.Fatalf("envelope tokens = %d > 60", got)
		}
	})
}

func TestDedupeStoreAndLRU(t *testing.T) {
	k1 := mcppolicy.DedupeKey("file.read", map[string]any{"path": "a.go", "fresh": true, "if_hash": "old"})
	k2 := mcppolicy.DedupeKey("file.read", map[string]any{"path": "a.go"})
	if k1 != k2 || len(k1) != 32 {
		t.Fatalf("dedupe keys mismatch: %q vs %q", k1, k2)
	}
	store := mcppolicy.NewDedupeStore()
	for i := 0; i <= mcppolicy.MaxKeysPerSession; i++ {
		store.Set("s1", fmt.Sprintf("k-%d", i), mcppolicy.DedupeEntry{Call: i, Hash: "h", Epoch: 1})
	}
	if _, ok := store.Get("s1", "k-0"); ok {
		t.Fatal("expected oldest key k-0 to be evicted")
	}
	if _, ok := store.Get("s1", fmt.Sprintf("k-%d", mcppolicy.MaxKeysPerSession)); !ok {
		t.Fatal("expected newest key to remain")
	}

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				key := fmt.Sprintf("c-%d-%d", id, i)
				store.Set("race", key, mcppolicy.DedupeEntry{Call: i, Hash: "abc"})
				store.Get("race", key)
			}
		}(g)
	}
	wg.Wait()
}

func TestExtendInputSchemaAndProfile(t *testing.T) {
	raw := json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"format":{"type":"string"}}}`)
	ext, own, changed := mcppolicy.ExtendInputSchema(raw, "file.read")
	if !changed || !own["format"] {
		t.Fatalf("expected extension and own format key: changed=%v own=%v", changed, own)
	}
	var obj map[string]any
	if err := json.Unmarshal(ext, &obj); err != nil {
		t.Fatal(err)
	}
	props := obj["properties"].(map[string]any)
	for _, k := range mcppolicy.AgentParamKeys {
		if _, ok := props[k]; !ok {
			t.Fatalf("missing agent param %q in extended schema", k)
		}
	}

	nonHot, _, changedNonHot := mcppolicy.ExtendInputSchema(raw, "workspace.update")
	if changedNonHot || string(nonHot) != string(raw) {
		t.Fatal("non-hot tool schema must remain untouched")
	}

	if s, err := mcppolicy.ParseProfile("", "off"); err != nil || s != mcppolicy.SettingOff {
		t.Fatalf("ParseProfile off = (%q, %v)", s, err)
	}
	if s, err := mcppolicy.ParseProfile("lean", ""); err != nil || s != mcppolicy.SettingLean {
		t.Fatalf("ParseProfile lean = (%q, %v)", s, err)
	}
	if _, err := mcppolicy.ParseProfile("bogus", ""); err == nil {
		t.Fatal("expected error for invalid profile")
	}
}
