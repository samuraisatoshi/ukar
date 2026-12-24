package oracleconsult

import "testing"

func TestIsLifecycleIntent_RequiresBothEntityAndVerb(t *testing.T) {
	cases := []struct {
		intent string
		want   bool
	}{
		{"meu card nao move para doing", true},
		{"preciso mover o card CD-1 para doing", true},
		{"nao consigo criar um epic novo", true},
		{"o sprint esta travado", true},
		{"qual o parametro do rag_search", false},
		{"card criteria required", false}, // entity only, no lifecycle verb
		{"criar um novo relatorio", false}, // verb only, no lifecycle entity
		{"", false},
	}
	for _, c := range cases {
		if got := isLifecycleIntent(c.intent); got != c.want {
			t.Errorf("isLifecycleIntent(%q) = %v, want %v", c.intent, got, c.want)
		}
	}
}

func TestExtractCardID_FindsFirstIDCaseSensitive(t *testing.T) {
	cases := []struct {
		intent string
		want   string
	}{
		{"card CD-777 nao move", "CD-777"},
		{"epic EP-106 travado", "EP-106"},
		{"nenhum id aqui", ""},
		{"cd-777 lowercase not matched", ""},
		{"CD-ORACLE-CONSULT-WIZARD precisa mover", "CD-ORACLE-CONSULT-WIZARD"},
	}
	for _, c := range cases {
		if got := extractCardID(c.intent); got != c.want {
			t.Errorf("extractCardID(%q) = %q, want %q", c.intent, got, c.want)
		}
	}
}

