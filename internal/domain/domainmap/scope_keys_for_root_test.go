package domainmap

import (
	"reflect"
	"testing"
)

func TestScopeKeysForRoot(t *testing.T) {
	goSyntax := ComputeScopeKey("/repo", "go", ExtractModeSyntax)
	goTypes := ComputeScopeKey("/repo", "go", ExtractModeTypeCheck)
	anySyntax := ComputeScopeKey("/repo", "", ExtractModeSyntax)
	other := ComputeScopeKey("/other", "go", ExtractModeSyntax)
	keys := []string{goSyntax, goTypes, anySyntax, other, ""}

	cases := []struct {
		name           string
		forms          []string
		language, mode string
		want           []string
	}{
		{"every layer of the root, legacy key never (sorted by key)", []string{"/repo"}, "", "", []string{goSyntax, goTypes, anySyntax}},
		{"narrowed to a language", []string{"/repo"}, "go", "", []string{goSyntax, goTypes}},
		{"narrowed to language and mode", []string{"/repo"}, "go", string(ExtractModeTypeCheck), []string{goTypes}},
		{"spelling and case do not matter", []string{"/REPO/"}, "", "", []string{goSyntax, goTypes, anySyntax}},
		{"any of several forms of the same root", []string{"/nowhere", "/other"}, "", "", []string{other}},
		{"unknown root matches nothing", []string{"/missing"}, "", "", []string{}},
		{"an empty form never matches", []string{""}, "", "", []string{}},
	}
	for _, c := range cases {
		got := ScopeKeysForRoot(keys, c.forms, c.language, c.mode)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
