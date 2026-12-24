package secsurfaceapp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

type fakeICGEntities []icg.Entity

func (f fakeICGEntities) Entities(context.Context, string) ([]icg.Entity, error) { return f, nil }

type fakeICGEdges struct {
	edges []icg.Edge
	err   error
}

func (f fakeICGEdges) Edges(context.Context, string) ([]icg.Edge, error) { return f.edges, f.err }

type fakeAuthModes map[string]deploy.AuthMode

func (f fakeAuthModes) AuthModes(context.Context, string) (map[string]deploy.AuthMode, error) {
	return f, nil
}

func icgEnt(env, typ, name, ingress string) icg.Entity {
	meta := json.RawMessage(`{}`)
	if ingress != "" {
		meta, _ = json.Marshal(map[string]string{"ingress": ingress})
	}
	return icg.Entity{ID: env + "-" + name, Env: env, TypeID: typ, Name: name, Metadata: meta}
}

func icgEdge(from, rel, to string) icg.Edge {
	return icg.Edge{FromID: from, ToID: to, RelationType: rel}
}

func infraCheck() secsurface.Check {
	return secsurface.Check{ID: "infra-attack-path", Severity: secsurface.SeverityCritical, Refs: []string{"cwe/CWE-306"},
		Detector: secsurface.Detector{Kind: secsurface.DetectorAttackPath, Params: map[string]string{"graph": "infra", "max_depth": "6"}}}
}

func infraFixture(t *testing.T) *infraPathDetector {
	t.Helper()
	tb, err := DefaultTBox()
	if err != nil {
		t.Fatal(err)
	}
	ents := fakeICGEntities{
		icgEnt("dev", "service", "api", "all"), icgEnt("dev", "service", "api2", ""), icgEnt("dev", "service_account", "sa", ""),
		icgEnt("dev", "firestore_database", "db", ""), icgEnt("dev", "service", "intern", "internal"), icgEnt("dev", "bucket", "files", ""),
		icgEnt("dev", "service", "iam", "all"), icgEnt("dev", "service", "unk", "all + free text"), icgEnt("dev", "service", "lonely", "all"),
		icgEnt("dev", "service", "cross", "all"), icgEnt("prod", "bucket", "prodfiles", ""),
	}
	edges := fakeICGEdges{edges: []icg.Edge{
		icgEdge("dev-api", "uses", "dev-sa"), icgEdge("dev-sa", "depends-on", "dev-db"),
		icgEdge("dev-api", "depends-on", "dev-api2"), icgEdge("dev-api2", "depends-on", "dev-api"), // a cycle
		icgEdge("dev-intern", "uses", "dev-files"), icgEdge("dev-iam", "uses", "dev-files"), icgEdge("dev-unk", "uses", "dev-files"),
		icgEdge("dev-cross", "uses", "prod-prodfiles"), // an edge between envs is not followed
	}}
	auth := fakeAuthModes{"dev-api": deploy.AuthModePublic, "dev-iam": deploy.AuthModeIAM, "dev-unk": deploy.AuthModePublic, "dev-cross": deploy.AuthModePublic}
	return &infraPathDetector{entities: ents, edges: edges, auth: auth, tbox: tb}
}

func TestInfraAttackPaths(t *testing.T) {
	d := infraFixture(t)
	res := d.Detect(context.Background(), secsurface.Target{Workspace: "W", Commit: "c"}, infraCheck())
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	got := map[string]secsurface.Outcome{}
	for _, o := range res.Outcomes {
		got[o.Subject] = o
	}
	want := map[string]secsurface.Verdict{
		"dev/service/api": secsurface.VerdictFail, "dev/service/api2": secsurface.VerdictNeedsEvidence,
		"dev/service/intern": secsurface.VerdictPass, "dev/service/iam": secsurface.VerdictPass, "dev/service/unk": secsurface.VerdictNeedsEvidence,
	}
	if len(got) != len(want) {
		t.Fatalf("outcomes: %+v", res.Outcomes)
	}
	for s, v := range want {
		if got[s].Verdict != v {
			t.Errorf("%s: %s, want %s (%v)", s, got[s].Verdict, v, got[s].Evidence)
		}
	}
	api := strings.Join(got["dev/service/api"].Evidence, "\n")
	if !strings.Contains(api, "path (CWE-306): dev/service/api -> dev/service_account/sa -> dev/firestore_database/db") {
		t.Errorf("the fail must hold the full path and the CWE id: %s", api)
	}
	if again := d.Detect(context.Background(), secsurface.Target{Workspace: "W"}, infraCheck()); again.Digest != res.Digest || res.Digest == "" {
		t.Error("the digest must be stable and set")
	}
}

func TestInfraAttackPathsNoEntryAndErrors(t *testing.T) {
	tb, _ := DefaultTBox()
	d := &infraPathDetector{entities: fakeICGEntities{icgEnt("dev", "service", "a", "all")}, edges: fakeICGEdges{}, auth: fakeAuthModes{}, tbox: tb}
	res := d.Detect(context.Background(), secsurface.Target{Workspace: "W"}, infraCheck())
	if res.Err != nil || len(res.Outcomes) != 1 || res.Outcomes[0].Subject != secsurface.SubjectCommit || res.Outcomes[0].Verdict != secsurface.VerdictPass {
		t.Errorf("no path at all is a pass on the commit: %+v", res)
	}
	d.edges = fakeICGEdges{err: errors.New("db down")}
	if res := d.Detect(context.Background(), secsurface.Target{Workspace: "W"}, infraCheck()); res.Err == nil || !strings.Contains(res.Err.Error(), "db down") {
		t.Errorf("a read error is an error, never an empty graph: %+v", res)
	}
}
