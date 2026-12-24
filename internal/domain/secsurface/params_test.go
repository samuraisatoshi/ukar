package secsurface

import (
	"errors"
	"strings"
	"testing"
)

func TestDetectorParams(t *testing.T) {
	fr := func(kv ...string) map[string]string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	cases := map[string]struct {
		kind   DetectorKind
		params map[string]string
		policy string
		want   string
	}{
		"file regex":          {DetectorFileRule, fr("glob", "**/*.ts", "mode", "forbid", "regex", "a+"), "", ""},
		"file json":           {DetectorFileRule, fr("glob", "firebase.json", "mode", "require", "json_key", "hosting.headers"), "", ""},
		"file json equals":    {DetectorFileRule, fr("glob", "a.json", "mode", "forbid", "json_key", "a.b", "json_equals", "true"), "", ""},
		"no glob":             {DetectorFileRule, fr("mode", "forbid", "regex", "a"), "", "needs glob"},
		"bad glob":            {DetectorFileRule, fr("glob", "[", "mode", "forbid", "regex", "a"), "", "glob"},
		"no mode":             {DetectorFileRule, fr("glob", "a", "regex", "a"), "", "mode forbid or require"},
		"both matchers":       {DetectorFileRule, fr("glob", "a", "mode", "forbid", "regex", "a", "json_key", "b"), "", "exactly one"},
		"no matcher":          {DetectorFileRule, fr("glob", "a", "mode", "forbid"), "", "exactly one"},
		"bad regex":           {DetectorFileRule, fr("glob", "a", "mode", "forbid", "regex", "("), "", "regex"},
		"empty key part":      {DetectorFileRule, fr("glob", "a", "mode", "forbid", "json_key", "a..b"), "", "empty part"},
		"equals with regex":   {DetectorFileRule, fr("glob", "a", "mode", "forbid", "regex", "a", "json_equals", "x"), "", "json_equals needs json_key"},
		"unknown param":       {DetectorFileRule, fr("glob", "a", "mode", "forbid", "regex", "a", "path", "x"), "", `no param "path"`},
		"snyk":                {DetectorSnyk, fr("fail_on", "high"), "", ""},
		"snyk no threshold":   {DetectorSnyk, nil, "", "fail_on"},
		"snyk bad threshold":  {DetectorSnyk, fr("fail_on", "urgent"), "", "fail_on"},
		"policy":              {DetectorICGPolicy, nil, "datastore-no-public-read", ""},
		"policy missing":      {DetectorICGPolicy, nil, "", "needs the field icg_policy"},
		"policy on file rule": {DetectorFileRule, fr("glob", "a", "mode", "forbid", "regex", "a"), "p", "icg_policy is set"},
		"attestation params":  {DetectorAttestation, fr("who", "x"), "", "takes no param"},
		"leak secrets":        {DetectorLeakGuard, fr("category", "secrets"), "", ""},
		"leak tailscale":      {DetectorLeakGuard, fr("category", "tailscale"), "", ""},
		"leak local_paths":    {DetectorLeakGuard, fr("category", "local_paths"), "", ""},
		"leak missing cat":    {DetectorLeakGuard, nil, "", "leak_guard needs category"},
		"leak bad cat":        {DetectorLeakGuard, fr("category", "emails"), "", "leak_guard needs category"},
		"leak extra param":    {DetectorLeakGuard, fr("category", "secrets", "glob", "*"), "", `no param "glob"`},
	}
	for name, tc := range cases {
		c := Check{ID: "c1", Class: "datastore", Severity: SeverityHigh, Rationale: "r", Fix: "f", Detector: Detector{Kind: tc.kind, Params: tc.params}, ICGPolicy: tc.policy}
		err := c.Validate()
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: want valid, got %v", name, err)
			}
			continue
		}
		if !errors.Is(err, ErrPackInvalid) || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "check c1") {
			t.Errorf("%s: want %q with the check id, got %v", name, tc.want, err)
		}
	}
}

// TestCheckVerdictsIsPerCheck: an unrelated unknown answer does not soften a definite fail.
func TestCheckVerdictsIsPerCheck(t *testing.T) {
	rs := smallOntology(t)
	cases := map[string]struct {
		a    Answers
		want map[string]Verdict
	}{
		"internet": {Answers{"fact:exposure": "internet"}, map[string]Verdict{"c-all": VerdictFail, "c-open": VerdictFail}},
		"internal": {Answers{"fact:exposure": "internal"}, map[string]Verdict{"c-all": VerdictFail, "c-open": VerdictPass}},
		"unknown":  {Answers{}, map[string]Verdict{"c-all": VerdictFail, "c-open": VerdictNeedsEvidence}},
	}
	for name, tc := range cases {
		got, _, err := rs.CheckVerdicts("db_a", tc.a)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for c, v := range tc.want {
			if got[c] != v {
				t.Errorf("%s: %s = %s, want %s", name, c, got[c], v)
			}
		}
	}
	if _, _, err := rs.CheckVerdicts("db_a", Answers{"fact:exposure": "public"}); err == nil {
		t.Errorf("a value outside the closed set must be an error")
	}
}
