package contract

import (
	"testing"
	"time"
)

func TestNewContract(t *testing.T) {
	now := time.Now()
	c, err := NewContract("contracts/api/v1/foo.md", ContractTypeRESTAPI, "acme-api", "contract-governance", "contracts/api/v1/foo.md", "hash1", now)
	if err != nil {
		t.Fatalf("NewContract: unexpected error: %v", err)
	}
	if c.Version != FirstSemVer {
		t.Fatalf("Version = %v, want FirstSemVer %v", c.Version, FirstSemVer)
	}
	if c.Status != StatusDraft {
		t.Fatalf("Status = %v, want StatusDraft", c.Status)
	}
	if c.OwnerDomain != "contract-governance" {
		t.Fatalf("OwnerDomain = %q, want contract-governance", c.OwnerDomain)
	}
}

func TestNewContract_Validation(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name             string
		id               string
		contractType     ContractType
		ownerWorkspaceID string
		ownerDomain      string
		vaultPath        string
		contentHash      string
		wantErr          error
	}{
		{"empty-id", "", ContractTypeRESTAPI, "W", "D", "path", "hash", ErrEmptyContractID},
		{"invalid-type", "id", ContractType("bogus"), "W", "D", "path", "hash", ErrInvalidContractType},
		{"empty-owner", "id", ContractTypeRESTAPI, "", "D", "path", "hash", ErrEmptyOwnerWorkspaceID},
		{"empty-owner-domain", "id", ContractTypeRESTAPI, "W", "", "path", "hash", ErrEmptyOwnerDomain},
		{"empty-vault-path", "id", ContractTypeRESTAPI, "W", "D", "", "hash", ErrEmptyVaultPath},
		{"empty-content-hash", "id", ContractTypeRESTAPI, "W", "D", "path", "", ErrEmptyContentHash},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewContract(tc.id, tc.contractType, tc.ownerWorkspaceID, tc.ownerDomain, tc.vaultPath, tc.contentHash, now)
			if err != tc.wantErr {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestContract_Bump(t *testing.T) {
	now := time.Now()
	c, _ := NewContract("id", ContractTypeRESTAPI, "W", "D", "path", "hash1", now)
	later := now.Add(time.Hour)
	if err := c.Bump(BumpMinor, "hash2", later); err != nil {
		t.Fatalf("Bump: unexpected error: %v", err)
	}
	if want := (SemVer{1, 1, 0}); c.Version != want {
		t.Fatalf("Version = %v, want %v", c.Version, want)
	}
	if c.ContentHash != "hash2" {
		t.Fatalf("ContentHash = %q, want hash2", c.ContentHash)
	}
	if !c.UpdatedAt.Equal(later) {
		t.Fatalf("UpdatedAt = %v, want %v", c.UpdatedAt, later)
	}
}

func TestContract_Bump_InvalidSeverity(t *testing.T) {
	now := time.Now()
	c, _ := NewContract("id", ContractTypeRESTAPI, "W", "D", "path", "hash1", now)
	if err := c.Bump("nonsense", "hash2", now); err != ErrInvalidBumpSeverity {
		t.Fatalf("error = %v, want ErrInvalidBumpSeverity", err)
	}
}

func TestContract_TransitionStatus(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name    string
		from    ContractStatus
		to      ContractStatus
		wantErr bool
	}{
		{"draft-to-stable", StatusDraft, StatusStable, false},
		{"stable-to-deprecated", StatusStable, StatusDeprecated, false},
		{"deprecated-to-sunset", StatusDeprecated, StatusSunset, false},
		{"draft-to-deprecated-skip", StatusDraft, StatusDeprecated, true},
		{"sunset-to-stable-backward", StatusSunset, StatusStable, true},
		{"stable-to-draft-backward", StatusStable, StatusDraft, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := NewContract("id", ContractTypeRESTAPI, "W", "D", "path", "hash1", now)
			c.Status = tc.from
			err := c.TransitionStatus(tc.to)
			if tc.wantErr {
				if err != ErrInvalidStatusTransition {
					t.Fatalf("error = %v, want ErrInvalidStatusTransition", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if c.Status != tc.to {
				t.Fatalf("Status = %v, want %v", c.Status, tc.to)
			}
		})
	}
}

func TestContractType_Valid(t *testing.T) {
	for _, ct := range []ContractType{ContractTypeRESTAPI, ContractTypeEventSchema, ContractTypeGRPC, ContractTypeSDKPackage, ContractTypeDataTaxonomy} {
		if !ct.Valid() {
			t.Fatalf("%s.Valid() = false, want true", ct)
		}
	}
	if ContractType("bogus").Valid() {
		t.Fatal("bogus.Valid() = true, want false")
	}
}
