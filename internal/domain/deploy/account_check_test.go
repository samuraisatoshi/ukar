package deploy

import (
	"encoding/json"
	"strings"
	"testing"
)

// CD-DEPLOY-SA-DRIFT-GATE, task T02: the pure check of the accounts.

const (
	dedicated   = "api-sa@acme-api-dev.iam.gserviceaccount.com"
	other       = "web-sa@acme-api-dev.iam.gserviceaccount.com"
	defaultComp = "123456789012-compute@developer.gserviceaccount.com"
)

func readLive(account string) LiveServiceConfig {
	return LiveServiceConfig{Found: true, State: LiveStateRead, ServiceAccount: account}
}

func TestAccountFindings_Match(t *testing.T) {
	for name, tc := range map[string]struct {
		declared []string
		live     string
	}{
		"same account":                                 {[]string{dedicated}, dedicated},
		"case and spaces differ":                       {[]string{"  API-SA@Acme-Api-Dev.iam.gserviceaccount.com "}, dedicated},
		"one of two declared":                          {[]string{other, dedicated}, dedicated},
		"blank entries are ignored":                    {[]string{"", "  ", dedicated}, dedicated},
		"declared default, live default":               {[]string{defaultComp}, ""},
		"dedicated and default declared, live default": {[]string{dedicated, defaultComp}, ""},
		"declared default is explicit live":            {[]string{defaultComp}, defaultComp},
	} {
		t.Run(name, func(t *testing.T) {
			gaps, notes := AccountFindings(tc.declared, readLive(tc.live))
			if len(gaps) != 0 || len(notes) != 0 {
				t.Errorf("gaps=%v notes=%v, want none", gaps, notes)
			}
		})
	}
}

func TestAccountFindings_MismatchIsAGapThatNamesBothSides(t *testing.T) {
	gaps, notes := AccountFindings([]string{dedicated}, readLive(other))
	if len(notes) != 0 || len(gaps) != 1 {
		t.Fatalf("gaps=%v notes=%v, want one gap", gaps, notes)
	}
	if !strings.Contains(gaps[0], dedicated) || !strings.Contains(gaps[0], other) {
		t.Errorf("the gap must name the declared and the live account: %q", gaps[0])
	}
}

// An account is a match only when the whole email is equal.
func TestAccountFindings_APartOfAnEmailIsNotAMatch(t *testing.T) {
	for name, tc := range map[string]struct{ declared, live string }{
		"declared is the start of live": {dedicated, dedicated + ".evil.example"},
		"live is the start of declared": {dedicated + ".evil.example", dedicated},
	} {
		t.Run(name, func(t *testing.T) {
			if gaps, _ := AccountFindings([]string{tc.declared}, readLive(tc.live)); len(gaps) != 1 {
				t.Errorf("gaps=%v, want one gap", gaps)
			}
		})
	}
}

func TestAccountFindings_AllDeclaredAccountsAreNamed(t *testing.T) {
	gaps, _ := AccountFindings([]string{dedicated, other}, readLive(defaultComp))
	if len(gaps) != 1 || !strings.Contains(gaps[0], dedicated) || !strings.Contains(gaps[0], other) {
		t.Errorf("the gap must name every declared account: %v", gaps)
	}
}

// The acme-api case: a dedicated account is declared and the live revision names none.
func TestAccountFindings_DedicatedAgainstTheDefaultAccountIsAGap(t *testing.T) {
	gaps, notes := AccountFindings([]string{dedicated}, readLive(""))
	if len(notes) != 0 || len(gaps) != 1 {
		t.Fatalf("gaps=%v notes=%v, want one gap", gaps, notes)
	}
	if !strings.Contains(gaps[0], dedicated) || !strings.Contains(gaps[0], "default account") {
		t.Errorf("the gap must name the declared account and the default account: %q", gaps[0])
	}
}

func TestAccountFindings_OnlyTheDefaultComputeSuffixCountsAsTheDefaultAccount(t *testing.T) {
	for _, d := range []string{defaultComp + ".evil.example", "x-compute@developer.gserviceaccount.org", "compute@developer.gserviceaccount.com.x"} {
		if gaps, _ := AccountFindings([]string{d}, readLive("")); len(gaps) != 1 {
			t.Errorf("declared %q: gaps=%v, want one gap", d, gaps)
		}
	}
}

func TestAccountFindings_AnExplicitDefaultAccountDiffersFromADedicatedOne(t *testing.T) {
	gaps, _ := AccountFindings([]string{dedicated}, readLive(defaultComp))
	if len(gaps) != 1 {
		t.Errorf("gaps=%v, want one gap", gaps)
	}
}

func TestAccountFindings_NoDeclaredAccountGivesANoteAndNoGap(t *testing.T) {
	for name, tc := range map[string]struct {
		declared []string
		live     string
		want     string
	}{
		"nil, explicit live":   {nil, dedicated, dedicated},
		"blank, explicit live": {[]string{" ", ""}, dedicated, dedicated},
		"nil, default live":    {nil, "", "default account"},
	} {
		t.Run(name, func(t *testing.T) {
			gaps, notes := AccountFindings(tc.declared, readLive(tc.live))
			if len(gaps) != 0 || len(notes) != 1 {
				t.Fatalf("gaps=%v notes=%v, want one note and no gap", gaps, notes)
			}
			if !strings.Contains(notes[0], tc.want) {
				t.Errorf("note %q must contain %q", notes[0], tc.want)
			}
		})
	}
}

// A service that the audit did not read gets no account finding: its own gap says why.
func TestAccountFindings_NoFindingWithoutAGoodRead(t *testing.T) {
	for name, live := range map[string]LiveServiceConfig{
		"not found":      {Found: false, State: LiveStateNotFound},
		"job, not read":  {Found: false, State: LiveStateJobExistsNotRead},
		"read error":     {Found: false, State: LiveStateReadError},
		"found false":    {Found: false, State: LiveStateRead, ServiceAccount: other},
		"state not read": {Found: true, State: LiveStateNotFound, ServiceAccount: other},
	} {
		t.Run(name, func(t *testing.T) {
			gaps, notes := AccountFindings([]string{dedicated}, live)
			if len(gaps) != 0 || len(notes) != 0 {
				t.Errorf("gaps=%v notes=%v, want none", gaps, notes)
			}
		})
	}
}

func TestCheckAccount_AddsToTheAuditAndKeepsTheOtherGaps(t *testing.T) {
	a := ServiceAudit{Service: "api", Live: readLive(other), Gaps: []string{"vpc_connector missing"}}
	got := a.CheckAccount([]string{dedicated})
	if len(got.Gaps) != 2 || got.Gaps[0] != "vpc_connector missing" || !strings.Contains(got.Gaps[1], "differs") {
		t.Errorf("gaps = %v", got.Gaps)
	}
	if len(a.Gaps) != 1 {
		t.Errorf("the input audit changed: %v", a.Gaps)
	}
	noted := ServiceAudit{Service: "api", Live: readLive(dedicated)}.CheckAccount(nil)
	if len(noted.Notes) != 1 || len(noted.Gaps) != 0 {
		t.Errorf("notes=%v gaps=%v", noted.Notes, noted.Gaps)
	}
}

func TestServiceAudit_NotesAreOmittedFromJSONWhenEmpty(t *testing.T) {
	b, err := json.Marshal(ServiceAudit{Service: "api"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "notes") {
		t.Errorf("an empty notes list must not appear: %s", b)
	}
	b, _ = json.Marshal(ServiceAudit{Service: "api", Notes: []string{"n"}})
	if !strings.Contains(string(b), `"notes":["n"]`) {
		t.Errorf("notes missing: %s", b)
	}
}
