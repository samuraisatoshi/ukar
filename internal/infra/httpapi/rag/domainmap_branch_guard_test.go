package raghttp

import "testing"

func TestRemoteDomainMapBranchGuard(t *testing.T) {
	localDSN := "postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable"
	remoteDSN := "postgres://u:p@ep-demo.aws.neon.tech:5432/neondb?sslmode=require"
	indexDSN := "postgres://ukar:ukar@localhost:5432/ukar_idx?sslmode=disable"

	// Localhost never warns or blocks.
	if res := checkRemoteDomainMapBranchGuardWithBranch(localDSN, "", "enforce", false, func() string { return "feat/x" }); res.Warning != "" || res.Blocked {
		t.Fatalf("local DB must not trigger guard: %+v", res)
	}
	// Split DB never warns or blocks.
	if res := checkRemoteDomainMapBranchGuardWithBranch(remoteDSN, indexDSN, "enforce", false, func() string { return "feat/x" }); res.Warning != "" || res.Blocked {
		t.Fatalf("split DB must not trigger guard: %+v", res)
	}
	// Default branch is safe on remote unified DB.
	if res := checkRemoteDomainMapBranchGuardWithBranch(remoteDSN, "", "enforce", false, func() string { return "main" }); res.Warning != "" || res.Blocked {
		t.Fatalf("main branch must not trigger guard: %+v", res)
	}
	// Warn mode emits warning without blocking.
	if res := checkRemoteDomainMapBranchGuardWithBranch(remoteDSN, "", "warn", false, func() string { return "feat/remote" }); res.Warning == "" || res.Blocked {
		t.Fatalf("expected warn without block: %+v", res)
	}
	// Enforce mode blocks feature branch unless force=true.
	if res := checkRemoteDomainMapBranchGuardWithBranch(remoteDSN, "", "enforce", false, func() string { return "feat/remote" }); !res.Blocked {
		t.Fatalf("expected block in enforce mode: %+v", res)
	}
	if res := checkRemoteDomainMapBranchGuardWithBranch(remoteDSN, "", "enforce", true, func() string { return "feat/remote" }); res.Blocked {
		t.Fatalf("force=true must bypass block: %+v", res)
	}
}
