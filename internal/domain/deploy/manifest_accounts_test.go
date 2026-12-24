package deploy

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestSetServiceAccount(t *testing.T) {
	tests := []struct {
		name    string
		current []string
		sa      string
		before  []string
		after   []string
		changed bool
	}{
		{"from empty", nil, "a@p.iam", []string{}, []string{"a@p.iam"}, true},
		{"replaces one", []string{"old@p.iam"}, "a@p.iam", []string{"old@p.iam"}, []string{"a@p.iam"}, true},
		{"leaves exactly one of two", []string{"x@p.iam", "y@p.iam"}, "a@p.iam", []string{"x@p.iam", "y@p.iam"}, []string{"a@p.iam"}, true},
		{"same account is no change", []string{"a@p.iam"}, "a@p.iam", []string{"a@p.iam"}, []string{"a@p.iam"}, false},
		{"trims the account", []string{"old@p.iam"}, "  a@p.iam\n", []string{"old@p.iam"}, []string{"a@p.iam"}, true},
		{"two copies of the same account collapse", []string{"a@p.iam", "a@p.iam"}, "a@p.iam", []string{"a@p.iam", "a@p.iam"}, []string{"a@p.iam"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SetServiceAccount(tt.current, tt.sa)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got.Before, tt.before) || !reflect.DeepEqual(got.After, tt.after) {
				t.Fatalf("got before=%v after=%v, want before=%v after=%v", got.Before, got.After, tt.before, tt.after)
			}
			if got.Changed() != tt.changed {
				t.Fatalf("Changed() = %v, want %v", got.Changed(), tt.changed)
			}
		})
	}
}

func TestSetServiceAccountRefusesAnEmptyAccount(t *testing.T) {
	for _, sa := range []string{"", "   ", "\t\n"} {
		_, err := SetServiceAccount([]string{"keep@p.iam"}, sa)
		if !errors.Is(err, ErrEmptyServiceAccount) {
			t.Fatalf("account %q: got %v, want ErrEmptyServiceAccount", sa, err)
		}
	}
}

func TestRemoveServiceAccount(t *testing.T) {
	tests := []struct {
		name    string
		current []string
		sa      string
		after   []string
	}{
		{"removes the only account", []string{"a@p.iam"}, "a@p.iam", []string{}},
		{"keeps the order of the others", []string{"x@p.iam", "a@p.iam", "y@p.iam"}, "a@p.iam", []string{"x@p.iam", "y@p.iam"}},
		{"removes each copy", []string{"a@p.iam", "x@p.iam", "a@p.iam"}, "a@p.iam", []string{"x@p.iam"}},
		{"trims the account", []string{"a@p.iam", "x@p.iam"}, " a@p.iam ", []string{"x@p.iam"}},
		{"matches a stored account with spaces", []string{" a@p.iam", "x@p.iam"}, "a@p.iam", []string{"x@p.iam"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := RemoveServiceAccount(tt.current, tt.sa)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got.After, tt.after) {
				t.Fatalf("after = %v, want %v", got.After, tt.after)
			}
			if !reflect.DeepEqual(got.Before, tt.current) {
				t.Fatalf("before = %v, want %v", got.Before, tt.current)
			}
			if !got.Changed() {
				t.Fatal("a removal must report a change")
			}
		})
	}
}

func TestRemoveServiceAccountRefusals(t *testing.T) {
	_, err := RemoveServiceAccount([]string{"a@p.iam"}, "zzz@p.iam")
	if !errors.Is(err, ErrServiceAccountNotInManifest) {
		t.Fatalf("absent account: got %v, want ErrServiceAccountNotInManifest", err)
	}
	_, err = RemoveServiceAccount(nil, "a@p.iam")
	if !errors.Is(err, ErrServiceAccountNotInManifest) {
		t.Fatalf("empty list: got %v, want ErrServiceAccountNotInManifest", err)
	}
	for _, sa := range []string{"", "  "} {
		_, err = RemoveServiceAccount([]string{"a@p.iam"}, sa)
		if !errors.Is(err, ErrEmptyServiceAccount) {
			t.Fatalf("account %q: got %v, want ErrEmptyServiceAccount", sa, err)
		}
	}
}

// The change owns its lists: a caller that edits the input afterwards, or the
// result, must not change the other side.
func TestAccountChangeDoesNotAliasTheInput(t *testing.T) {
	current := []string{"a@p.iam", "b@p.iam"}
	set, err := SetServiceAccount(current, "c@p.iam")
	if err != nil {
		t.Fatal(err)
	}
	current[0] = "changed"
	if set.Before[0] != "a@p.iam" {
		t.Fatalf("set before aliases the input: %v", set.Before)
	}
	rem, err := RemoveServiceAccount([]string{"a@p.iam", "b@p.iam"}, "a@p.iam")
	if err != nil {
		t.Fatal(err)
	}
	rem.Before[0] = "changed"
	if rem.After[0] != "b@p.iam" {
		t.Fatalf("remove lists share a backing array: after=%v", rem.After)
	}
}

func TestAccountChangeEncodesEmptyListsAsArrays(t *testing.T) {
	ch, err := RemoveServiceAccount([]string{"a@p.iam"}, "a@p.iam")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(ch)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"before":["a@p.iam"],"after":[]}`; got != want {
		t.Fatalf("json = %s, want %s", got, want)
	}
	set, _ := SetServiceAccount(nil, "a@p.iam")
	b, _ = json.Marshal(set)
	if got, want := string(b), `{"before":[],"after":["a@p.iam"]}`; got != want {
		t.Fatalf("json = %s, want %s", got, want)
	}
}

func TestAccountChangeChanged(t *testing.T) {
	tests := []struct {
		name          string
		before, after []string
		want          bool
	}{
		{"equal", []string{"a", "b"}, []string{"a", "b"}, false},
		{"both empty", []string{}, []string{}, false},
		{"length differs", []string{"a"}, []string{"a", "b"}, true},
		{"same length, one differs", []string{"a", "b"}, []string{"a", "c"}, true},
		{"order differs", []string{"a", "b"}, []string{"b", "a"}, true},
	}
	for _, tt := range tests {
		if got := (AccountChange{Before: tt.before, After: tt.after}).Changed(); got != tt.want {
			t.Errorf("%s: Changed() = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestMaskedSecretKeys(t *testing.T) {
	tests := []struct {
		name string
		vars []EnvVar
		want []string
	}{
		{"none", nil, nil},
		{"a real reference is fine", []EnvVar{{Key: "DB", Value: "db-pass:3", Secret: true}}, nil},
		{"an empty secret is fine", []EnvVar{{Key: "DB", Value: "", Secret: true}}, nil},
		{"a plain literal with the text is fine", []EnvVar{{Key: "NOTE", Value: "***", Secret: false}}, nil},
		{"a secret with the mask is listed", []EnvVar{{Key: "DB", Value: "***", Secret: true}}, []string{"DB"}},
		{"the mask with spaces is listed", []EnvVar{{Key: "DB", Value: " ***\n", Secret: true}}, []string{"DB"}},
		{"a longer text that holds the mask is fine", []EnvVar{{Key: "DB", Value: "a***b", Secret: true}}, nil},
		{"keeps the manifest order and skips the others", []EnvVar{
			{Key: "B", Value: "***", Secret: true},
			{Key: "OK", Value: "ref:1", Secret: true},
			{Key: "A", Value: "***", Secret: true},
		}, []string{"B", "A"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := MaskedSecretKeys(tt.vars); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
