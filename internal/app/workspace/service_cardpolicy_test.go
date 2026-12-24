package workspace_test

import (
	"context"
	"errors"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// downRepo is a repository whose FindByID fails with an error that is not "not found", as a database fault does.
type downRepo struct{ *getInfoFakeRepo }

func (downRepo) FindByID(context.Context, string) (*workspace.Workspace, error) {
	return nil, errors.New("db is down")
}

// stored reads the workspace record that is stored, not the one that the call returned.
func stored(t *testing.T, repo *getInfoFakeRepo, id string) *workspace.Workspace {
	t.Helper()
	w, err := repo.FindByID(context.Background(), id)
	if err != nil {
		t.Fatalf("FindByID(%q): %v", id, err)
	}
	return w
}

func TestRegister_ANewWorkspaceGetsV2AndTheStoredRecordHasIt(t *testing.T) {
	repo := newGetInfoRepo(t, "WS-OTHER", "/other")
	svc := appworkspace.NewWorkspaceService(repo, nil)

	if _, err := svc.Register(context.Background(), "WS-NEW", "new", "/new"); err != nil {
		t.Fatalf("Register: %v", err)
	}
	rec := stored(t, repo, "WS-NEW")
	if got := rec.Metadata[workspace.MetadataKeyCardPolicy]; got != "v2" {
		t.Fatalf("stored card_policy = %v, want the string v2", got)
	}
	if workspace.CardPolicyOf(rec) != workspace.CardPolicyV2 {
		t.Fatal("a new workspace is not v2")
	}
	if workspace.CardPolicyOf(stored(t, repo, "WS-OTHER")) != workspace.CardPolicyV1 {
		t.Fatal("registering a new workspace changed another workspace")
	}
}

func TestRegister_ASecondRegistrationOfAV1WorkspaceNeverSetsV2(t *testing.T) {
	repo := newGetInfoRepo(t, "WS-OLD", "/old") // a workspace from before the setting: no key
	svc := appworkspace.NewWorkspaceService(repo, nil)

	if _, err := svc.Register(context.Background(), "WS-OLD", "old", "/old"); err != nil {
		t.Fatalf("Register: %v", err)
	}
	rec := stored(t, repo, "WS-OLD")
	if workspace.CardPolicyOf(rec) != workspace.CardPolicyV1 {
		t.Fatalf("a second registration moved a v1 workspace to %q", workspace.CardPolicyOf(rec))
	}
	if _, has := rec.Metadata[workspace.MetadataKeyCardPolicy]; has {
		t.Fatalf("a second registration wrote a card_policy key into an old record: %v", rec.Metadata)
	}
}

func TestRegister_ASecondRegistrationKeepsTheStoredValueOfV1AndOfV2(t *testing.T) {
	for _, want := range []workspace.CardPolicy{workspace.CardPolicyV1, workspace.CardPolicyV2} {
		repo := newGetInfoRepo(t, "WS-KEEP", "/keep")
		if err := stored(t, repo, "WS-KEEP").SetCardPolicy(want); err != nil {
			t.Fatal(err)
		}
		svc := appworkspace.NewWorkspaceService(repo, nil)
		if _, err := svc.Register(context.Background(), "WS-KEEP", "keep", "/keep"); err != nil {
			t.Fatalf("Register: %v", err)
		}
		if got := stored(t, repo, "WS-KEEP").Metadata[workspace.MetadataKeyCardPolicy]; got != string(want) {
			t.Fatalf("stored card_policy after a second registration = %v, want %q", got, want)
		}
	}
}

func TestRegister_AReadErrorThatIsNotNotFoundNeverSetsV2(t *testing.T) {
	inner := newGetInfoRepo(t, "WS-OTHER", "/other")
	svc := appworkspace.NewWorkspaceService(downRepo{inner}, nil)

	// The database fault hides whether the workspace exists. The safe value is v1.
	if _, err := svc.Register(context.Background(), "WS-MAYBE", "maybe", "/maybe"); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if workspace.CardPolicyOf(stored(t, inner, "WS-MAYBE")) != workspace.CardPolicyV1 {
		t.Fatal("a read error gave v2: the workspace may already exist as v1")
	}
}

func TestSetCardPolicy_ChangesTheStoredRecordInBothDirections(t *testing.T) {
	repo := newGetInfoRepo(t, "WS-SET", "/set")
	svc := appworkspace.NewWorkspaceService(repo, nil)
	for _, want := range []workspace.CardPolicy{workspace.CardPolicyV2, workspace.CardPolicyV1, workspace.CardPolicyV2} {
		got, err := svc.SetCardPolicy(context.Background(), "WS-SET", want)
		if err != nil {
			t.Fatalf("SetCardPolicy(%q): %v", want, err)
		}
		if workspace.CardPolicyOf(got) != want || workspace.CardPolicyOf(stored(t, repo, "WS-SET")) != want {
			t.Fatalf("policy is not %q after the call", want)
		}
	}
}

func TestSetCardPolicy_ABadValueIsRefusedAndTheStoredRecordIsUnchanged(t *testing.T) {
	repo := newGetInfoRepo(t, "WS-BAD", "/bad")
	svc := appworkspace.NewWorkspaceService(repo, nil)
	if _, err := svc.SetCardPolicy(context.Background(), "WS-BAD", workspace.CardPolicyV2); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []workspace.CardPolicy{"", "V2", "v3", " v2"} {
		if _, err := svc.SetCardPolicy(context.Background(), "WS-BAD", bad); err == nil {
			t.Fatalf("SetCardPolicy(%q): want an error", bad)
		}
		if workspace.CardPolicyOf(stored(t, repo, "WS-BAD")) != workspace.CardPolicyV2 {
			t.Fatalf("a refused value %q changed the stored policy", bad)
		}
	}
}

func TestSetCardPolicy_AnUnknownWorkspaceIsNotFound(t *testing.T) {
	svc := appworkspace.NewWorkspaceService(newGetInfoRepo(t, "WS-X", "/x"), nil)
	if _, err := svc.SetCardPolicy(context.Background(), "WS-NONE", workspace.CardPolicyV2); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
}

func TestSetCardPolicy_KeepsEveryOtherFieldOfTheRecord(t *testing.T) {
	repo := newGetInfoRepo(t, "WS-FIELDS", "/fields")
	rec := stored(t, repo, "WS-FIELDS")
	rec.Description, rec.PrimaryLanguage, rec.Metadata["other_key"] = "a description", "Go", "keep"
	svc := appworkspace.NewWorkspaceService(repo, nil)
	if _, err := svc.SetCardPolicy(context.Background(), "WS-FIELDS", workspace.CardPolicyV2); err != nil {
		t.Fatal(err)
	}
	after := stored(t, repo, "WS-FIELDS")
	if after.Description != "a description" || after.PrimaryLanguage != "Go" || after.Metadata["other_key"] != "keep" || after.Directory != "/fields" {
		t.Fatalf("another field changed: %+v", after)
	}
}
