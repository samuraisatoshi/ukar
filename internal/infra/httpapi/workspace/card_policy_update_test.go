package wshttp_test

// EP-GROOMING-DETERMINISM, card CD-GROOMING-DET-POLICY-VERSION T03: workspace.update takes the optional
// card_policy. Absent changes nothing. v1 and v2 are stored. Any other value is refused with HTTP 400 before
// any other field of the same call is applied.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// copyingRepo gives a copy of the record on each read, as the database does. The record that a call returns is
// then not the stored one, and a handler that returns a stale record shows it.
type copyingRepo struct{ *gitRootFakeRepo }

func (r copyingRepo) FindByID(ctx context.Context, id string) (*workspace.Workspace, error) {
	w, err := r.gitRootFakeRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	c := *w
	c.Metadata = make(map[string]interface{}, len(w.Metadata))
	for k, v := range w.Metadata {
		c.Metadata[k] = v
	}
	return &c, nil
}

func policyFixture(t *testing.T, id string, set workspace.CardPolicy) (*gitRootFakeRepo, *wshttp.WorkspaceHandlers) {
	t.Helper()
	repo := newGitRootFakeRepo()
	w := &workspace.Workspace{ID: workspace.MustWorkspaceID(id), Name: id, Directory: t.TempDir(), Status: workspace.StatusActive, Description: "before"}
	if set != "" {
		if err := w.SetCardPolicy(set); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.Save(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	return repo, wshttp.NewWorkspaceHandlers(appworkspace.NewWorkspaceService(copyingRepo{repo}, nil), nil)
}

// storedPolicy returns the stored value of card_policy and whether the key is there at all.
func storedPolicy(repo *gitRootFakeRepo, id string) (interface{}, bool) {
	v, ok := repo.byID[id].Metadata[workspace.MetadataKeyCardPolicy]
	return v, ok
}

func postRaw(t *testing.T, h *wshttp.WorkspaceHandlers, tool, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/tools/"+tool, bytes.NewReader([]byte(body)))
	rec := httptest.NewRecorder()
	mux := http.NewServeMux()
	h.Register(mux)
	mux.ServeHTTP(rec, req)
	return rec
}

func TestHandleUpdate_CardPolicy_AbsentChangesNothing(t *testing.T) {
	for _, start := range []workspace.CardPolicy{"", workspace.CardPolicyV1, workspace.CardPolicyV2} {
		start := start
		t.Run("start_"+string(start), func(t *testing.T) {
			repo, h := policyFixture(t, "WS-POL-A", start)
			before, hadBefore := storedPolicy(repo, "WS-POL-A")
			rec := doUpdate(t, h, map[string]any{"id": "WS-POL-A", "description": "after"})
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
			}
			after, hasAfter := storedPolicy(repo, "WS-POL-A")
			if hadBefore != hasAfter || before != after {
				t.Fatalf("a call with no card_policy changed the policy: %v (%v) -> %v (%v)", before, hadBefore, after, hasAfter)
			}
			if repo.byID["WS-POL-A"].Description != "after" {
				t.Fatal("the other field was not updated")
			}
		})
	}
}

func TestHandleUpdate_CardPolicy_NullIsAbsent(t *testing.T) {
	repo, h := policyFixture(t, "WS-POL-N", workspace.CardPolicyV2)
	rec := postRaw(t, h, "workspace.update", `{"id":"WS-POL-N","card_policy":null,"description":"after"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	if v, _ := storedPolicy(repo, "WS-POL-N"); v != "v2" {
		t.Fatalf("a null card_policy changed the policy to %v", v)
	}
}

func TestHandleUpdate_CardPolicy_V1AndV2AreStoredInBothDirections(t *testing.T) {
	repo, h := policyFixture(t, "WS-POL-B", "") // an old record: no key
	for _, want := range []string{"v2", "v1", "v2", "v1"} {
		rec := doUpdate(t, h, map[string]any{"id": "WS-POL-B", "card_policy": want})
		if rec.Code != http.StatusOK {
			t.Fatalf("set %s: status = %d; body=%s", want, rec.Code, rec.Body.String())
		}
		if v, _ := storedPolicy(repo, "WS-POL-B"); v != want {
			t.Fatalf("stored = %v, want the string %q", v, want)
		}
		if got := workspace.CardPolicyOf(repo.byID["WS-POL-B"]); string(got) != want {
			t.Fatalf("CardPolicyOf = %q, want %q", got, want)
		}
		// The answer of the call and the answer of workspace.info both show the value.
		for name, body := range map[string]string{"update": rec.Body.String(), "info": postRaw(t, h, "workspace.info", `{"id":"WS-POL-B"}`).Body.String()} {
			if !strings.Contains(body, `"card_policy":"`+want+`"`) {
				t.Fatalf("the %s answer does not show card_policy=%s: %s", name, want, body)
			}
		}
	}
}

func TestHandleUpdate_CardPolicy_AnythingElseGets400WithTheAllowedValues(t *testing.T) {
	bad := []string{"", "V2", "V1", "v3", "v0", " v2", "v2 ", "v2\n", "two", "true", "1"}
	for _, start := range []workspace.CardPolicy{"", workspace.CardPolicyV1, workspace.CardPolicyV2} {
		for _, value := range bad {
			start, value := start, value
			t.Run("start_"+string(start)+"_value_"+strings.TrimSpace(value), func(t *testing.T) {
				repo, h := policyFixture(t, "WS-POL-C", start)
				before, hadBefore := storedPolicy(repo, "WS-POL-C")
				// The same call has a good field. A refused call must apply nothing.
				rec := doUpdate(t, h, map[string]any{"id": "WS-POL-C", "card_policy": value, "description": "must not apply"})
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body.String())
				}
				if body := rec.Body.String(); !strings.Contains(body, `\"v1\"`) || !strings.Contains(body, `\"v2\"`) {
					t.Fatalf("the error does not name the allowed values: %s", body)
				}
				after, hasAfter := storedPolicy(repo, "WS-POL-C")
				if hadBefore != hasAfter || before != after {
					t.Fatalf("a refused value changed the policy: %v -> %v", before, after)
				}
				if repo.byID["WS-POL-C"].Description != "before" {
					t.Fatal("a refused call applied another field of the same call")
				}
			})
		}
	}
}

func TestHandleUpdate_CardPolicy_ANonStringIsRefused(t *testing.T) {
	repo, h := policyFixture(t, "WS-POL-D", workspace.CardPolicyV2)
	for _, raw := range []string{`{"id":"WS-POL-D","card_policy":2}`, `{"id":"WS-POL-D","card_policy":true}`, `{"id":"WS-POL-D","card_policy":["v1"]}`} {
		if rec := postRaw(t, h, "workspace.update", raw); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400; body=%s", raw, rec.Code, rec.Body.String())
		}
		if v, _ := storedPolicy(repo, "WS-POL-D"); v != "v2" {
			t.Fatalf("%s: the policy changed to %v", raw, v)
		}
	}
}

func TestHandleUpdate_CardPolicy_AnUnknownWorkspaceIs404(t *testing.T) {
	_, h := policyFixture(t, "WS-POL-E", "")
	rec := doUpdate(t, h, map[string]any{"id": "WS-NONE", "card_policy": "v2"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleUpdate_CardPolicy_AppliesWithTheOtherFieldsOfTheCall(t *testing.T) {
	repo, h := policyFixture(t, "WS-POL-F", workspace.CardPolicyV1)
	rec := doUpdate(t, h, map[string]any{"id": "WS-POL-F", "card_policy": "v2", "description": "after", "status": "archived"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	got := repo.byID["WS-POL-F"]
	if workspace.CardPolicyOf(got) != workspace.CardPolicyV2 || got.Description != "after" || got.Status != workspace.StatusArchived {
		t.Fatalf("the call did not apply every field: policy=%q description=%q status=%q", workspace.CardPolicyOf(got), got.Description, got.Status)
	}
	if !strings.Contains(rec.Body.String(), `"card_policy":"v2"`) {
		t.Fatalf("the answer does not show the policy: %s", rec.Body.String())
	}
}

func TestHandleUpdate_CardPolicy_KeepsTheOtherMetadataKeys(t *testing.T) {
	repo, h := policyFixture(t, "WS-POL-G", "")
	repo.byID["WS-POL-G"].Metadata = map[string]interface{}{"owner_note": "keep me"}
	if rec := doUpdate(t, h, map[string]any{"id": "WS-POL-G", "card_policy": "v2"}); rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	if repo.byID["WS-POL-G"].Metadata["owner_note"] != "keep me" {
		t.Fatalf("another metadata key was lost: %v", repo.byID["WS-POL-G"].Metadata)
	}
}

// TestHandleUpdate_CardPolicy_TheSourceFollowsTheUpdateAtOnce runs the chain that grooming uses: the update through
// the handler, then the policy source of the application layer over the same repository.
func TestHandleUpdate_CardPolicy_TheSourceFollowsTheUpdateAtOnce(t *testing.T) {
	repo, h := policyFixture(t, "WS-POL-H", "")
	src := appworkspace.CardPolicySourceFor(repo)
	ctx := context.Background()
	if src(ctx, "WS-POL-H") != workspace.CardPolicyV1 {
		t.Fatal("an old record must be v1")
	}
	for _, want := range []workspace.CardPolicy{workspace.CardPolicyV2, workspace.CardPolicyV1, workspace.CardPolicyV2} {
		if rec := doUpdate(t, h, map[string]any{"id": "WS-POL-H", "card_policy": string(want)}); rec.Code != http.StatusOK {
			t.Fatalf("set %s: status = %d", want, rec.Code)
		}
		if got := src(ctx, "WS-POL-H"); got != want {
			t.Fatalf("after set %s the source gives %s", want, got)
		}
	}
}

// TestHandleUpdate_CardPolicy_TheJSONKeyIsSnakeCase: the contract name is card_policy. A camelCase name is not a
// field of this call, so it changes nothing.
func TestHandleUpdate_CardPolicy_TheJSONKeyIsSnakeCase(t *testing.T) {
	repo, h := policyFixture(t, "WS-POL-I", workspace.CardPolicyV1)
	raw, _ := json.Marshal(map[string]any{"id": "WS-POL-I", "cardPolicy": "v2"})
	// The handler may ignore an unknown name (200) or refuse it (400). Both leave the policy alone.
	if rec := postRaw(t, h, "workspace.update", string(raw)); rec.Code != http.StatusOK && rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	if v, _ := storedPolicy(repo, "WS-POL-I"); v != "v1" {
		t.Fatalf("a camelCase name changed the policy to %v", v)
	}
}
