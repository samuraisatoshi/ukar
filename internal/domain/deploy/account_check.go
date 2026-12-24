package deploy

import (
	"fmt"
	"strings"
)

// defaultComputeSuffix ends the email of the default Compute Engine account of a project.
// Spec: 11-Domain-Reference/CD-DEPLOY-SA-DRIFT-GATE-spec.
const defaultComputeSuffix = "-compute@developer.gserviceaccount.com"

// AccountFindings compares the declared accounts with the account of the live template (pure). It gives no finding unless the read was good.
// An empty live account after a good read is the default account. Spec: 11-Domain-Reference/CD-DEPLOY-SA-DRIFT-GATE-spec.
func AccountFindings(declared []string, live LiveServiceConfig) (gaps, notes []string) {
	if !live.Found || live.EffectiveState() != LiveStateRead {
		return nil, nil
	}
	want := normalizeAccounts(declared)
	got := normalizeAccount(live.ServiceAccount)
	if len(want) == 0 {
		return nil, []string{noDeclaredNote(got)}
	}
	if got == "" {
		if anyDefaultCompute(want) {
			return nil, nil
		}
		return []string{fmt.Sprintf("service account declared in the manifest (%s) but the live revision names none, so it runs as the default account", strings.Join(want, ", "))}, nil
	}
	for _, w := range want {
		if w == got {
			return nil, nil
		}
	}
	return []string{fmt.Sprintf("service account differs: the manifest declares %s and the live revision uses %s", strings.Join(want, ", "), got)}, nil
}

// CheckAccount adds the account gaps and notes to the audit of one service.
func (a ServiceAudit) CheckAccount(declared []string) ServiceAudit {
	gaps, notes := AccountFindings(declared, a.Live)
	a.Gaps = append(a.Gaps, gaps...)
	a.Notes = append(a.Notes, notes...)
	return a
}

func noDeclaredNote(liveAccount string) string {
	if liveAccount != "" {
		return "the manifest declares no service account, so the audit made no check; the live service account is " + liveAccount
	}
	return "the manifest declares no service account, so the audit made no check; the live revision runs as the default account"
}

func normalizeAccount(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// normalizeAccounts drops blank entries and keeps the order of the manifest.
func normalizeAccounts(ss []string) []string {
	var out []string
	for _, s := range ss {
		if n := normalizeAccount(s); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func anyDefaultCompute(accounts []string) bool {
	for _, a := range accounts {
		if strings.HasSuffix(a, defaultComputeSuffix) {
			return true
		}
	}
	return false
}
