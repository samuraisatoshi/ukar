package contract

import (
	"testing"
	"time"
)

func TestNewContractDependent(t *testing.T) {
	now := time.Now()
	d, err := NewContractDependent("contracts/api/v1/foo.md", "acme-api", "contract-governance", "BACK-END", "deploy-governance", now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.ContractID != "contracts/api/v1/foo.md" || d.DependentWorkspaceID != "BACK-END" || d.DependentDomain != "deploy-governance" {
		t.Fatalf("unexpected dependent: %+v", d)
	}
}

func TestNewContractDependent_Validation(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name                 string
		contractID           string
		ownerWorkspaceID     string
		ownerDomain          string
		dependentWorkspaceID string
		dependentDomain      string
		wantErr              error
	}{
		{"empty-contract-id", "", "acme-api", "contract-governance", "BACK-END", "deploy-governance", ErrEmptyContractID},
		{"empty-dependent-workspace", "c1", "acme-api", "contract-governance", "", "deploy-governance", ErrEmptyDependentWorkspaceID},
		{"empty-dependent-domain", "c1", "acme-api", "contract-governance", "BACK-END", "", ErrEmptyDependentDomain},
		{"self-dependency-same-workspace-same-domain", "c1", "acme-api", "contract-governance", "acme-api", "contract-governance", ErrSelfDependency},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewContractDependent(tc.contractID, tc.ownerWorkspaceID, tc.ownerDomain, tc.dependentWorkspaceID, tc.dependentDomain, now)
			if err != tc.wantErr {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestNewContractDependent_SameWorkspaceDifferentDomain_NotSelfDependency(t *testing.T) {
	now := time.Now()
	d, err := NewContractDependent("c1", "acme-api", "contract-governance", "acme-api", "deploy-governance", now)
	if err != nil {
		t.Fatalf("expected no error for same-workspace-different-domain, got: %v", err)
	}
	if d.DependentWorkspaceID != "acme-api" || d.DependentDomain != "deploy-governance" {
		t.Fatalf("unexpected dependent: %+v", d)
	}
}
