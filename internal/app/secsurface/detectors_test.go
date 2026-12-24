package secsurfaceapp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

var tgt = secsurface.Target{Workspace: "WS", Commit: "c0ffee"}

type memTree map[string]string

func (m memTree) ResolveCommit(context.Context, string) (string, error) { return tgt.Commit, nil }
func (m memTree) ListFiles(context.Context, string) (secsurface.TreeListing, error) {
	return secsurface.TreeListing{Files: m.files()}, nil
}
func (m memTree) ReadFile(_ context.Context, f secsurface.TreeFile) ([]byte, error) {
	b, ok := m[f.Path]
	if !ok {
		return nil, errors.New("object missing")
	}
	return []byte(b), nil
}
func (m memTree) files() []secsurface.TreeFile {
	var out []secsurface.TreeFile
	for p, b := range m {
		out = append(out, secsurface.TreeFile{Path: p, OID: p, Size: int64(len(b))})
	}
	return out
}

func fileCheck(kv ...string) secsurface.Check {
	p := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		p[kv[i]] = kv[i+1]
	}
	return secsurface.Check{ID: "f1", Detector: secsurface.Detector{Kind: secsurface.DetectorFileRule, Params: p}}
}

func TestFileRuleDetector(t *testing.T) {
	tree := memTree{"src/a.ts": "ok\nconst key = 'AIzaSECRETSECRET'\n", "firebase.json": `{"hosting":{"headers":[1]},"x":{"public":true}}`, "bad.json": "{"}
	d := &fileRuleDetector{tree: tree, files: tree.files()}
	cases := map[string]struct {
		c       secsurface.Check
		want    secsurface.Verdict
		evid    string
		wantErr bool
	}{
		"forbid hit":      {fileCheck("glob", "src/**/*.ts", "mode", "forbid", "regex", "AIza[0-9A-Z]+"), secsurface.VerdictFail, "src/a.ts:2", false},
		"forbid miss":     {fileCheck("glob", "src/**/*.ts", "mode", "forbid", "regex", "password"), secsurface.VerdictPass, "no match in 1 files", false},
		"require key":     {fileCheck("glob", "firebase.json", "mode", "require", "json_key", "hosting.headers"), secsurface.VerdictPass, "firebase.json", false},
		"require missing": {fileCheck("glob", "firebase.json", "mode", "require", "json_key", "hosting.csp"), secsurface.VerdictFail, "requires one", false},
		"forbid equals":   {fileCheck("glob", "firebase.json", "mode", "forbid", "json_key", "x.public", "json_equals", "true"), secsurface.VerdictFail, "firebase.json", false},
		"invalid json":    {fileCheck("glob", "*.json", "mode", "forbid", "json_key", "a"), "", "", true},
	}
	for name, tc := range cases {
		r := d.Detect(context.Background(), tgt, tc.c)
		if tc.wantErr {
			if r.Err == nil || !strings.Contains(r.Err.Error(), "bad.json") {
				t.Errorf("%s: want an error that names the file, got %+v", name, r)
			}
			continue
		}
		if r.Err != nil || len(r.Outcomes) != 1 || r.Outcomes[0].Verdict != tc.want || !strings.Contains(strings.Join(r.Outcomes[0].Evidence, ";"), tc.evid) {
			t.Errorf("%s: %+v", name, r)
		}
		for _, e := range r.Outcomes[0].Evidence {
			if strings.Contains(e, "SECRET") {
				t.Errorf("%s: the evidence must not copy the matched text: %q", name, e)
			}
		}
	}
	big := &fileRuleDetector{tree: tree, files: []secsurface.TreeFile{{Path: "src/big.ts", Size: secsurface.MaxMarkerRead + 1}}}
	r := big.Detect(context.Background(), tgt, fileCheck("glob", "src/**/*.ts", "mode", "forbid", "regex", "x"))
	if r.Outcomes[0].Verdict != secsurface.VerdictNeedsEvidence {
		t.Errorf("a file over the cap is never a pass: %+v", r)
	}
}

type fakePolicies struct {
	results  []icgapp.EnvRuleResult
	entities int
	active   map[string]bool
}

func (f fakePolicies) CollectAllEnvs(context.Context, string) ([]icgapp.EnvRuleResult, int, error) {
	return f.results, f.entities, nil
}
func (f fakePolicies) ActivePolicyIDs(context.Context) (map[string]bool, error) { return f.active, nil }

func rr(env, ent, pol string, pass, skipped bool) icgapp.EnvRuleResult {
	return icgapp.EnvRuleResult{Env: env, RuleResult: icgapp.RuleResult{EntityID: ent, PolicyID: pol, Pass: pass, Skipped: skipped, Detail: "d"}}
}

func TestICGPolicyDetector(t *testing.T) {
	c := secsurface.Check{ID: "p1", ICGPolicy: "pol", Detector: secsurface.Detector{Kind: secsurface.DetectorICGPolicy}}
	active := map[string]bool{"pol": true, "other": true}
	cases := map[string]struct {
		f       fakePolicies
		want    []secsurface.Verdict
		wantErr string
	}{
		"mixed":       {fakePolicies{[]icgapp.EnvRuleResult{rr("prod", "e1", "pol", true, false), rr("prod", "e2", "pol", false, false), rr("dev", "e3", "pol", false, true), rr("dev", "e4", "other", false, false)}, 4, active}, []secsurface.Verdict{"pass", "fail", "needs_evidence"}, ""},
		"inactive":    {fakePolicies{nil, 1, map[string]bool{"other": true}}, nil, "not an active ICG policy"},
		"no result":   {fakePolicies{[]icgapp.EnvRuleResult{rr("prod", "e4", "other", true, false)}, 1, active}, nil, "gave no result"},
		"no entities": {fakePolicies{nil, 0, active}, []secsurface.Verdict{"needs_evidence"}, ""},
	}
	for name, tc := range cases {
		r := (&icgPolicyDetector{policies: tc.f}).Detect(context.Background(), tgt, c)
		if tc.wantErr != "" {
			if r.Err == nil || !strings.Contains(r.Err.Error(), tc.wantErr) {
				t.Errorf("%s: want %q, got %+v", name, tc.wantErr, r)
			}
			continue
		}
		var got []secsurface.Verdict
		for _, o := range r.Outcomes {
			got = append(got, o.Verdict)
		}
		if r.Err != nil || len(got) != len(tc.want) {
			t.Fatalf("%s: %+v", name, r)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%s: outcome %d = %s, want %s", name, i, got[i], tc.want[i])
			}
		}
	}
}

type fakeScans struct {
	raw   string
	found bool
}

func (f fakeScans) Get(context.Context, string, string) ([]byte, bool, error) {
	return []byte(f.raw), f.found, nil
}

func TestSnykDetector(t *testing.T) {
	c := secsurface.Check{ID: "s1", Detector: secsurface.Detector{Kind: secsurface.DetectorSnyk, Params: map[string]string{"fail_on": "high"}}}
	file := func(commit, sev string) string {
		return `{"commit":"` + commit + `","tool":"snyk-code","issues":[{"id":"go/Ssti","severity":"` + sev + `","path":"a.go"}]}`
	}
	cases := map[string]struct {
		s       fakeScans
		want    secsurface.Verdict
		wantErr string
	}{
		"missing":       {fakeScans{"", false}, secsurface.VerdictNeedsEvidence, ""},
		"under":         {fakeScans{file(tgt.Commit, "medium"), true}, secsurface.VerdictPass, ""},
		"over":          {fakeScans{file(tgt.Commit, "critical"), true}, secsurface.VerdictFail, ""},
		"other commit":  {fakeScans{file("deadbeef", "low"), true}, "", "not \"c0ffee\""},
		"malformed":     {fakeScans{"{", true}, "", "scan file"},
		"unknown field": {fakeScans{`{"commit":"c0ffee","issues":[],"ok":true}`, true}, "", "unknown field"},
		"bad severity":  {fakeScans{file(tgt.Commit, "urgent"), true}, "", "unknown severity"},
	}
	for name, tc := range cases {
		r := (&snykDetector{scans: tc.s}).Detect(context.Background(), tgt, c)
		if tc.wantErr != "" {
			if r.Err == nil || !strings.Contains(r.Err.Error(), tc.wantErr) {
				t.Errorf("%s: want %q, got %+v", name, tc.wantErr, r)
			}
			continue
		}
		if r.Err != nil || r.Outcomes[0].Verdict != tc.want {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

type fakeEntities []icg.Entity

func (f fakeEntities) Entities(context.Context, string) ([]icg.Entity, error) { return f, nil }

func ent(id, typ string, meta map[string]any) icg.Entity {
	raw, _ := json.Marshal(meta)
	return icg.Entity{ID: id, TypeID: typ, Env: "prod", Metadata: raw}
}

// TestOntologyDetectorIsPerCheck: reads_secret is unknown, yet the public invoker check is a definite fail.
func TestOntologyDetectorIsPerCheck(t *testing.T) {
	tb := defaultTBox(t)
	rs, err := loadWithPacks(t, tb, DefaultSources())
	if err != nil {
		t.Fatal(err)
	}
	d := &ontologyDetector{rules: rs, tbox: tb, entities: fakeEntities{
		ent("open", "service", map[string]any{"exposure": "internet", "public_invoker": true, "auth_mode": "iam"}),
		ent("blank", "service", nil),
		ent("closed", "service", map[string]any{"exposure": "internal", "public_invoker": false, "auth_mode": "iam"}),
	}}
	c := secsurface.Check{ID: "no-unauthenticated-public-invoke", Detector: secsurface.Detector{Kind: secsurface.DetectorOntologyRule}}
	r := d.Detect(context.Background(), tgt, c)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	want := map[string]secsurface.Verdict{"prod/open": "fail", "prod/blank": "needs_evidence", "prod/closed": "pass"}
	if len(r.Outcomes) != 3 {
		t.Fatalf("outcomes %+v", r.Outcomes)
	}
	for _, o := range r.Outcomes {
		if want[o.Subject] != o.Verdict {
			t.Errorf("%s: %s, want %s (%v)", o.Subject, o.Verdict, want[o.Subject], o.Evidence)
		}
	}
	d.entities = fakeEntities{ent("bad", "service", map[string]any{"exposure": "public"})}
	if r := d.Detect(context.Background(), tgt, c); r.Err == nil {
		t.Errorf("a value outside the fact vocabulary must be an error")
	}
}

func TestAttestationNeverPasses(t *testing.T) {
	r := attestationDetector{}.Detect(context.Background(), tgt, secsurface.Check{ID: "a"})
	if r.Outcomes[0].Verdict != secsurface.VerdictNeedsEvidence {
		t.Errorf("%+v", r)
	}
}
