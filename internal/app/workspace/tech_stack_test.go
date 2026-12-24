package workspace_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

// readOnlyRepo fails the test on each write, so that ReadStack proves it writes no workspace record.
type readOnlyRepo struct {
	t    *testing.T
	byID map[string]*workspace.Workspace
}

func (r *readOnlyRepo) FindByID(_ context.Context, id string) (*workspace.Workspace, error) {
	if w, ok := r.byID[id]; ok {
		return w, nil
	}
	return nil, workspace.ErrNotFound
}
func (r *readOnlyRepo) FindByDirectory(context.Context, string) (*workspace.Workspace, error) {
	return nil, nil
}
func (r *readOnlyRepo) List(context.Context, string) ([]*workspace.Workspace, error) { return nil, nil }
func (r *readOnlyRepo) Save(context.Context, *workspace.Workspace) error {
	r.t.Fatal("ReadStack must not save a workspace")
	return nil
}
func (r *readOnlyRepo) Delete(context.Context, string) error {
	r.t.Fatal("ReadStack must not delete a workspace")
	return nil
}
func (r *readOnlyRepo) DeleteChecked(context.Context, string, bool) (map[string]int, error) {
	r.t.Fatal("ReadStack must not delete a workspace")
	return nil, nil
}
func (r *readOnlyRepo) FindByDirectoryPrefix(context.Context, string) (*workspace.Workspace, error) {
	return nil, nil
}
func (r *readOnlyRepo) Search(context.Context, string) ([]*workspace.Workspace, error) {
	return nil, nil
}
func (r *readOnlyRepo) FindGroupMembers(context.Context, string) ([]*workspace.Workspace, error) {
	return nil, nil
}

func TestEmbeddedTechVocabParses(t *testing.T) {
	v, err := appworkspace.ParseTechVocab(ontology.TechVocabYAML)
	if err != nil {
		t.Fatalf("embedded tech vocabulary: %v", err)
	}
	if len(v.Hash) != 64 {
		t.Fatalf("hash %q must be the SHA-256 hex of the file", v.Hash)
	}
	for _, p := range []string{"gcp", "aws", "azure", "cloudflare"} {
		r := v.Read([]string{p}, "")
		if !reflect.DeepEqual(r.Platforms, []string{p}) {
			t.Errorf("tech %q must imply platform %q, got %v", p, p, r.Platforms)
		}
	}
}

func TestParseTechVocabRefusesUnknownKey(t *testing.T) {
	_, err := appworkspace.ParseTechVocab([]byte("version: 1\nclasses: [language]\nextra: 1\n"))
	if !errors.Is(err, workspace.ErrTechVocabInvalid) {
		t.Fatalf("want ErrTechVocabInvalid, got %v", err)
	}
}

// TestReadStackCardCriteria covers the criteria of CD-WORKSPACE-STACK-VOCAB with synthetic workspaces.
func TestReadStackCardCriteria(t *testing.T) {
	repo := &readOnlyRepo{t: t, byID: map[string]*workspace.Workspace{
		"ws-flutter": {TechStack: []string{"Dart,Flutter,Firebase,GCP"}},
		"ws-python":  {TechStack: []string{"Python", "python", "Zig"}},
		"ws-multi":   {TechStack: []string{"Cloudflare Workers", "AWS Lambda", "Cosmos DB"}},
		"ws-target":  {TechStack: []string{"Microsoft Azure"}, DeployTarget: workspace.DeployAWSECS},
		"ws-docker":  {TechStack: []string{"GCP, Docker"}},
		"ws-azure":   {TechStack: []string{"Go"}, DeployTarget: "azure"},
	}}
	svc := appworkspace.NewWorkspaceService(repo, nil)
	read := func(id string) workspace.StackReading {
		r, err := svc.ReadStack(context.Background(), id)
		if err != nil {
			t.Fatalf("read stack %s: %v", id, err)
		}
		return r
	}

	if r := read("ws-flutter"); !reflect.DeepEqual(r.Techs, []string{"dart", "firebase", "flutter", "gcp"}) ||
		!reflect.DeepEqual(r.Platforms, []string{"gcp"}) || r.PlatformSource != workspace.PlatformFromTechs {
		t.Errorf("flutter stack: got %+v", r)
	}
	r := read("ws-python")
	if !reflect.DeepEqual(r.Techs, []string{"python"}) || len(r.Findings) == 0 || r.Findings[0].Kind != workspace.FindingUnknownTech || r.Findings[0].Value != "Zig" {
		t.Errorf("python stack: got %+v", r)
	}
	if r := read("ws-multi"); !reflect.DeepEqual(r.Platforms, []string{"aws", "azure", "cloudflare"}) {
		t.Errorf("multi-cloud stack: got %+v", r)
	}
	if r := read("ws-docker"); !reflect.DeepEqual(r.Platforms, []string{"gcp"}) || len(r.Findings) != 0 {
		t.Errorf("docker runs on any host and must not make the platform ambiguous: got %+v", r)
	}
	if r := read("ws-azure"); !reflect.DeepEqual(r.Platforms, []string{"azure"}) || r.PlatformSource != workspace.PlatformFromDeployTarget {
		t.Errorf("deploy target azure: got %+v", r)
	}
	if r := read("ws-target"); !reflect.DeepEqual(r.Platforms, []string{"aws"}) || r.PlatformSource != workspace.PlatformFromDeployTarget {
		t.Errorf("deploy target stack: got %+v", r)
	}
	if _, err := svc.ReadStack(context.Background(), "ws-missing"); !errors.Is(err, workspace.ErrNotFound) {
		t.Errorf("missing workspace: want ErrNotFound, got %v", err)
	}
}
