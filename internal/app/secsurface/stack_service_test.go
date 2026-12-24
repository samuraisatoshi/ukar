package secsurfaceapp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	secsurfaceinfra "github.com/samuraisatoshi/ukar/internal/infra/secsurface"
)

type fakeStack struct{ r workspace.StackReading }

func (f fakeStack) ReadStack(context.Context, string) (workspace.StackReading, error) {
	return f.r, nil
}

type fakeTypes struct{ manifests, entities []string }

func (f fakeTypes) ManifestTypes(context.Context, string) ([]string, error) { return f.manifests, nil }
func (f fakeTypes) EntityTypes(context.Context, string) ([]string, error)   { return f.entities, nil }

// fixtureRepo makes a git repository with one commit. Synthetic files only; no real project data.
func fixtureRepo(t *testing.T, files map[string]string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q")
	for p, body := range files {
		writeFile(t, filepath.Join(dir, p), body)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "fixture")
	return dir, strings.TrimSpace(gitRun(t, dir, "rev-parse", "HEAD"))
}

func writeFile(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	base := []string{"-C", dir, "-c", "user.name=fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "-c", "init.defaultBranch=main"}
	cmd := exec.Command("git", append(base, args...)...)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

// samplePacks: the real packs plus synthetic stack packs, so that each fixture has a pack to turn on.
func samplePacks(t *testing.T) secsurface.PackSet {
	set := defaultPacks(t)
	for id, techs := range map[string][]string{"sample-firebase": {"firebase", "firestore"}, "sample-go-postgres": {"go", "postgres"}, "sample-android": {"android"}, "sample-node": {"nodejs"}} {
		set.Packs = append(set.Packs, secsurface.Pack{ID: id, Version: "0", Layer: secsurface.LayerStack, Activation: secsurface.Activation{Techs: techs}, File: id + ".yaml"})
	}
	return set
}

func resolveFixture(t *testing.T, packs secsurface.PackSet, stack workspace.StackReading, dir, rev string) secsurface.Resolution {
	t.Helper()
	r, err := NewStackResolver(fakeStack{stack}, fakeTypes{}, packs, realStackVocab(t))
	if err != nil {
		t.Fatalf("resolver: %v", err)
	}
	res, err := r.Resolve(context.Background(), "WS", secsurfaceinfra.NewGitTreeReader(dir), rev)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	return res
}

func activeIDs(r secsurface.Resolution) []string {
	var ids []string
	for _, a := range r.Active {
		ids = append(ids, a.ID)
	}
	return ids
}

func TestFixtureReposGiveTheExpectedPacks(t *testing.T) {
	cases := map[string]struct {
		files map[string]string
		want  []string
	}{
		"firebase web app": {map[string]string{"firebase.json": "{}", "firestore.rules": "rules_version = '2';", "web/package.json": `{"name":"w"}`},
			[]string{"attack-paths", "core-surface", "firebase-rtdb", "firebase-storage", "firestore", "genome", "leak-and-privacy", "sample-firebase", "sample-node"}},
		"go with postgres": {map[string]string{"go.mod": "module x\n\nrequire github.com/jackc/pgx/v5 v5.0.0\n", "cmd/main.go": "package main"},
			[]string{"attack-paths", "core-surface", "genome", "leak-and-privacy", "sample-go-postgres"}},
		"android app": {map[string]string{"app/src/main/AndroidManifest.xml": "<manifest/>", "settings.gradle": ""},
			[]string{"attack-paths", "core-surface", "genome", "leak-and-privacy", "sample-android"}},
	}
	for name, tc := range cases {
		dir, sha := fixtureRepo(t, tc.files)
		res := resolveFixture(t, samplePacks(t), workspace.StackReading{}, dir, sha[:8])
		if got := activeIDs(res); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: active %v, want %v", name, got, tc.want)
		}
		if res.Commit != sha {
			t.Errorf("%s: a short SHA must resolve to the full commit id, got %s", name, res.Commit)
		}
		for _, f := range res.Findings {
			if f.Kind == secsurface.FindingUnknownStackSurface {
				t.Errorf("%s: every marker tech has a sample pack, got %+v", name, f)
			}
		}
	}
}

// TestMarkerWithNoPackIsAFinding: with only the real packs, an AWS tree gives unknown-stack-surface, and a Firebase tree does not.
func TestMarkerWithNoPackIsAFinding(t *testing.T) {
	fb, fbSHA := fixtureRepo(t, map[string]string{"firebase.json": "{}", "firestore.rules": ""})
	for _, f := range resolveFixture(t, defaultPacks(t), workspace.StackReading{}, fb, fbSHA).Findings {
		if f.Kind == secsurface.FindingUnknownStackSurface {
			t.Errorf("the Firebase packs cover the Firebase markers, got %+v", f)
		}
	}
	dir, sha := fixtureRepo(t, map[string]string{"cdk.json": "{}"})
	res := resolveFixture(t, defaultPacks(t), workspace.StackReading{}, dir, sha)
	var got []string
	for _, f := range res.Findings {
		if f.Kind == secsurface.FindingUnknownStackSurface {
			got = append(got, f.Value)
		}
	}
	if !reflect.DeepEqual(got, []string{"aws"}) {
		t.Errorf("findings %v", res.Findings)
	}
}

// TestDirtyTreeDoesNotChangeTheResult: modified, untracked and staged changes are not read.
func TestDirtyTreeDoesNotChangeTheResult(t *testing.T) {
	dir, sha := fixtureRepo(t, map[string]string{"go.mod": "module x\n", "README.md": "x"})
	clean := resolveFixture(t, samplePacks(t), workspace.StackReading{}, dir, sha)
	writeFile(t, filepath.Join(dir, "go.mod"), "module x\n\nrequire github.com/lib/pq v1.0.0\n")
	writeFile(t, filepath.Join(dir, "app/src/main/AndroidManifest.xml"), "<manifest/>")
	writeFile(t, filepath.Join(dir, "firebase.json"), "{}")
	gitRun(t, dir, "add", "firebase.json")
	dirty := resolveFixture(t, samplePacks(t), workspace.StackReading{}, dir, sha)
	if !reflect.DeepEqual(clean, dirty) {
		t.Errorf("the result must follow the commit:\nclean %+v\ndirty %+v", clean, dirty)
	}
}

// TestDeclaredTechNotInTreeStillLoads: the TechStack names Android; the tree has only Go.
func TestDeclaredTechNotInTreeStillLoads(t *testing.T) {
	dir, sha := fixtureRepo(t, map[string]string{"go.mod": "module x\n"})
	res := resolveFixture(t, samplePacks(t), workspace.StackReading{Techs: []string{"android"}, VocabHash: "v"}, dir, sha)
	for _, a := range res.Active {
		if a.ID == "sample-android" && reflect.DeepEqual(a.Sources, []string{"tech_stack:android"}) {
			return
		}
	}
	t.Errorf("the declared tech must turn its pack on: %+v", res.Active)
}

// TestSubmoduleIsAFinding: a submodule is named in a finding, never only counted.
func TestSubmoduleIsAFinding(t *testing.T) {
	dir, sha := fixtureRepo(t, map[string]string{"go.mod": "module x\n"})
	gitRun(t, dir, "update-index", "--add", "--cacheinfo", "160000,"+sha+",mobile/app")
	gitRun(t, dir, "commit", "-q", "-m", "submodule")
	res := resolveFixture(t, samplePacks(t), workspace.StackReading{}, dir, "HEAD")
	for _, f := range res.Findings {
		if f.Kind == secsurface.FindingUnscannedSubmodule && f.Value == "mobile/app" {
			return
		}
	}
	t.Errorf("want an unscanned-submodule finding for mobile/app, got %+v", res.Findings)
}

func TestUnknownCommitIsAnError(t *testing.T) {
	dir, _ := fixtureRepo(t, map[string]string{"a": "b"})
	r, err := NewStackResolver(fakeStack{}, fakeTypes{}, samplePacks(t), realStackVocab(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, rev := range []string{"0123456789abcdef0123456789abcdef01234567", "--output=x", ""} {
		if _, err := r.Resolve(context.Background(), "WS", secsurfaceinfra.NewGitTreeReader(dir), rev); err == nil {
			t.Errorf("rev %q must be an error", rev)
		}
	}
}
