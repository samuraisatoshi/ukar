package workspace_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

func newWS(t *testing.T) *workspace.Workspace {
	t.Helper()
	w, err := workspace.NewWorkspace("WS-POLICY", "policy", "/tmp/policy")
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestCardPolicyOf_OnlyTheExactStringV2GivesV2(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		value interface{}
		set   bool
		want  workspace.CardPolicy
	}{
		{"missing key", nil, false, workspace.CardPolicyV1},
		{"v1", "v1", true, workspace.CardPolicyV1},
		{"v2", "v2", true, workspace.CardPolicyV2},
		{"empty string", "", true, workspace.CardPolicyV1},
		{"upper case V2", "V2", true, workspace.CardPolicyV1},
		{"v2 with a space before", " v2", true, workspace.CardPolicyV1},
		{"v2 with a space after", "v2 ", true, workspace.CardPolicyV1},
		{"v2 with a newline", "v2\n", true, workspace.CardPolicyV1},
		{"a later version", "v3", true, workspace.CardPolicyV1},
		{"the word two", "two", true, workspace.CardPolicyV1},
		{"a number", 2, true, workspace.CardPolicyV1},
		{"a boolean", true, true, workspace.CardPolicyV1},
		{"a list", []string{"v2"}, true, workspace.CardPolicyV1},
		{"a nil value", nil, true, workspace.CardPolicyV1},
		{"the type CardPolicy, not a string", workspace.CardPolicyV2, true, workspace.CardPolicyV1},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := newWS(t)
			if tc.set {
				w.Metadata[workspace.MetadataKeyCardPolicy] = tc.value
			}
			if got := workspace.CardPolicyOf(w); got != tc.want {
				t.Fatalf("CardPolicyOf = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCardPolicyOf_NilWorkspaceAndNilMetadataGiveV1(t *testing.T) {
	t.Parallel()
	if got := workspace.CardPolicyOf(nil); got != workspace.CardPolicyV1 {
		t.Fatalf("nil workspace = %q, want v1", got)
	}
	w := newWS(t)
	w.Metadata = nil
	if got := workspace.CardPolicyOf(w); got != workspace.CardPolicyV1 {
		t.Fatalf("nil metadata = %q, want v1", got)
	}
}

func TestSetCardPolicy_StoresOnlyV1AndV2(t *testing.T) {
	t.Parallel()
	w := newWS(t)
	for _, p := range []workspace.CardPolicy{workspace.CardPolicyV2, workspace.CardPolicyV1, workspace.CardPolicyV2} {
		if err := w.SetCardPolicy(p); err != nil {
			t.Fatalf("SetCardPolicy(%q): %v", p, err)
		}
		if got := w.Metadata[workspace.MetadataKeyCardPolicy]; got != string(p) {
			t.Fatalf("stored %v (%T), want the string %q", got, got, p)
		}
		if got := workspace.CardPolicyOf(w); got != p {
			t.Fatalf("CardPolicyOf = %q, want %q", got, p)
		}
	}
}

func TestSetCardPolicy_RefusesAnyOtherValueAndChangesNothing(t *testing.T) {
	t.Parallel()
	for _, bad := range []workspace.CardPolicy{"", "V2", "v3", " v2", "v2 ", "two"} {
		w := newWS(t)
		if err := w.SetCardPolicy(workspace.CardPolicyV2); err != nil {
			t.Fatal(err)
		}
		err := w.SetCardPolicy(bad)
		if err == nil {
			t.Fatalf("SetCardPolicy(%q): want an error", bad)
		}
		if !strings.Contains(err.Error(), `"v1"`) || !strings.Contains(err.Error(), `"v2"`) {
			t.Fatalf("the error does not name the allowed values: %v", err)
		}
		if got := w.Metadata[workspace.MetadataKeyCardPolicy]; got != "v2" {
			t.Fatalf("a refused value changed the metadata to %v", got)
		}
	}
}

func TestSetCardPolicy_CreatesTheMetadataMapWhenItIsNil(t *testing.T) {
	t.Parallel()
	w := newWS(t)
	w.Metadata = nil
	if err := w.SetCardPolicy(workspace.CardPolicyV2); err != nil {
		t.Fatal(err)
	}
	if workspace.CardPolicyOf(w) != workspace.CardPolicyV2 {
		t.Fatal("the policy was not stored")
	}
}

func TestSetCardPolicy_KeepsTheOtherMetadataKeys(t *testing.T) {
	t.Parallel()
	w := newWS(t)
	w.Metadata["owner_note"] = "keep me"
	if err := w.SetCardPolicy(workspace.CardPolicyV2); err != nil {
		t.Fatal(err)
	}
	if w.Metadata["owner_note"] != "keep me" {
		t.Fatalf("another key was lost: %v", w.Metadata)
	}
}

func TestSetCardPolicy_MovesUpdatedAtForward(t *testing.T) {
	t.Parallel()
	w := newWS(t)
	w.UpdatedAt = time.Unix(0, 0) // the distant past, so that only a real update can move it
	if err := w.SetCardPolicy(workspace.CardPolicyV2); err != nil {
		t.Fatal(err)
	}
	if !w.UpdatedAt.After(time.Unix(0, 0)) {
		t.Fatalf("UpdatedAt = %v: the record was not touched", w.UpdatedAt)
	}
}

func TestCardPolicy_SurvivesTheJSONFormOfTheMetadata(t *testing.T) {
	t.Parallel()
	// The store keeps the metadata as JSON. The setting must read back as the same policy, as a string.
	w := newWS(t)
	if err := w.SetCardPolicy(workspace.CardPolicyV2); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(w.Metadata)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]interface{}
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	stored := workspace.ReconstituteWorkspace(workspace.Workspace{Metadata: back})
	if got := workspace.CardPolicyOf(stored); got != workspace.CardPolicyV2 {
		t.Fatalf("after a JSON round trip CardPolicyOf = %q, want v2 (%s)", got, raw)
	}
}

func TestCardPolicyV1IsTheValueOfAnOldRecord(t *testing.T) {
	t.Parallel()
	// A record from before this setting has no key: it is v1 and nothing in it changes.
	old := workspace.ReconstituteWorkspace(workspace.Workspace{Metadata: map[string]interface{}{"some_old_key": "x"}})
	if got := workspace.CardPolicyOf(old); got != workspace.CardPolicyV1 {
		t.Fatalf("an old record = %q, want v1", got)
	}
	if len(old.Metadata) != 1 {
		t.Fatalf("reading the policy changed the metadata: %v", old.Metadata)
	}
}
