package raghttp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

type vaultRootWorkspaceRepo struct {
	workspace *wsdomain.Workspace
	err       error
}

func (r *vaultRootWorkspaceRepo) FindByID(context.Context, string) (*wsdomain.Workspace, error) {
	return r.workspace, r.err
}
func (*vaultRootWorkspaceRepo) FindByDirectory(context.Context, string) (*wsdomain.Workspace, error) {
	return nil, nil
}
func (*vaultRootWorkspaceRepo) List(context.Context, string) ([]*wsdomain.Workspace, error) {
	return nil, nil
}
func (*vaultRootWorkspaceRepo) Save(context.Context, *wsdomain.Workspace) error { return nil }
func (*vaultRootWorkspaceRepo) Delete(context.Context, string) error            { return nil }
func (*vaultRootWorkspaceRepo) DeleteChecked(context.Context, string, bool) (map[string]int, error) {
	return nil, nil
}
func (*vaultRootWorkspaceRepo) FindByDirectoryPrefix(context.Context, string) (*wsdomain.Workspace, error) {
	return nil, nil
}
func (*vaultRootWorkspaceRepo) Search(context.Context, string) ([]*wsdomain.Workspace, error) {
	return nil, nil
}
func (*vaultRootWorkspaceRepo) FindGroupMembers(context.Context, string) ([]*wsdomain.Workspace, error) {
	return nil, nil
}

func TestResolveVaultRoot_UsesWorkspaceDirectoryAndExplicitConvention(t *testing.T) {
	root := t.TempDir()
	for _, vaultRel := range []string{"obsidian_vault", "obsidian-vault"} {
		t.Run(vaultRel, func(t *testing.T) {
			if err := os.Mkdir(filepath.Join(root, vaultRel), 0o755); err != nil {
				t.Fatal(err)
			}
			repo := &vaultRootWorkspaceRepo{workspace: &wsdomain.Workspace{Directory: root, VaultRel: vaultRel}}
			gotRoot, gotRel, err := resolveVaultRoot(context.Background(), repo, "UKAR-CLI-V3")
			if err != nil {
				t.Fatalf("resolveVaultRoot: %v", err)
			}
			if gotRoot != root || gotRel != vaultRel {
				t.Fatalf("got (%q, %q), want (%q, %q)", gotRoot, gotRel, root, vaultRel)
			}
		})
	}
}

func TestResolveVaultRoot_FailsClosedForUnresolvedOrUnsafeWorkspaceConfig(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "vault"), 0o755); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name        string
		workspaceID string
		repo        wsdomain.WorkspaceRepository
	}{
		{name: "missing workspace ID"},
		{name: "missing repository", workspaceID: "UKAR-CLI-V3"},
		{name: "workspace lookup failure", workspaceID: "UKAR-CLI-V3", repo: &vaultRootWorkspaceRepo{err: errors.New("missing")}},
		{name: "missing directory", workspaceID: "UKAR-CLI-V3", repo: &vaultRootWorkspaceRepo{workspace: &wsdomain.Workspace{VaultRel: "vault"}}},
		{name: "missing vault rel", workspaceID: "UKAR-CLI-V3", repo: &vaultRootWorkspaceRepo{workspace: &wsdomain.Workspace{Directory: root}}},
		{name: "absolute vault rel", workspaceID: "UKAR-CLI-V3", repo: &vaultRootWorkspaceRepo{workspace: &wsdomain.Workspace{Directory: root, VaultRel: "/tmp/vault"}}},
		{name: "escaping vault rel", workspaceID: "UKAR-CLI-V3", repo: &vaultRootWorkspaceRepo{workspace: &wsdomain.Workspace{Directory: root, VaultRel: "../vault"}}},
		{name: "missing vault directory", workspaceID: "UKAR-CLI-V3", repo: &vaultRootWorkspaceRepo{workspace: &wsdomain.Workspace{Directory: root, VaultRel: "missing"}}},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := resolveVaultRoot(context.Background(), tt.repo, tt.workspaceID)
			if err == nil {
				t.Fatal("resolveVaultRoot: want error")
			}
			if tt.workspaceID != "" && !strings.Contains(err.Error(), tt.workspaceID) {
				t.Fatalf("error %q does not name workspace", err)
			}
		})
	}
}
