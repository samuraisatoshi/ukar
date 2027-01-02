package releasegov

import (
	"strings"
	"testing"
	"time"
)

func TestPolicyValidateAndProtectedBranches(t *testing.T) {
	p := DefaultPolicy()
	if err := p.Validate(); err != nil {
		t.Fatalf("default policy must be valid: %v", err)
	}
	if !p.IsProtectedBranch("main") || !p.IsProtectedBranch("release/v1.6") || p.IsProtectedBranch("feat/demo") {
		t.Fatalf("unexpected protected branch match")
	}
	bad := p
	bad.Visibility = "internal"
	if err := bad.Validate(); err == nil {
		t.Fatal("expected error for invalid visibility")
	}
	if IsValidBranchName("--upload-pack") || IsValidBranchName("a..b") ||
		IsValidBranchName("+main") || IsValidBranchName("+HEAD:main") || IsValidBranchName(":feature") ||
		!IsValidBranchName("release/v1.6") {
		t.Fatal("branch name validation failed")
	}
	for _, protected := range []string{"no-hardcoded-secrets", "no-tailscale-host-or-ip-leak", "no-local-user-path-leak"} {
		badIgn := p
		badIgn.SecSurfaceIgnoreChecks = []string{protected}
		if err := badIgn.Validate(); err == nil {
			t.Fatalf("expected error when ignoring %s", protected)
		}
	}
	ign := p
	ign.SecSurfaceIgnoreChecks = []string{"code-attack-path"}
	if err := ign.Validate(); err != nil {
		t.Fatalf("expected valid non-leak ignore check: %v", err)
	}
	if got := ign.CountBlockingSecSurfaceFails([]string{"critical code-attack-path"}); got != 0 {
		t.Fatalf("expected 0 blocking after ignoring code-attack-path, got %d", got)
	}
	if got := ign.CountBlockingSecSurfaceFails([]string{"critical no-hardcoded-secrets", "critical code-attack-path"}); got != 1 {
		t.Fatalf("leak check must never be ignored, got %d", got)
	}
}

func TestCheckReleaseBranchWindow(t *testing.T) {
	findings := CheckReleaseBranchWindow([]string{"release/v1.6", "release/v1.5", "release/v1.4", "release/v1.3"}, 2)
	if len(findings) != 2 {
		t.Fatalf("want 2 stale branch findings, got %+v", findings)
	}
	if len(CheckReleaseBranchWindow([]string{"release/v1.6", "release/v1.5", "release/v2.0"}, 2)) != 0 {
		t.Fatal("parallel major branches must not exceed window")
	}
}

func TestScanUnifiedDiffNoRawLeak(t *testing.T) {
	fakeAWS := "AKIA" + "1234567890ABCDEF"
	fakeHost := "node1." + "privnet" + ".ts" + ".net"
	fakeIP := "100." + "77.10.20"
	fakeUser := "/Users/" + "jdoe/secret"
	diff := strings.Join([]string{
		"diff --git a/app.go b/app.go",
		"+++ b/app.go",
		"@@ -0,0 +1,4 @@",
		"+key := \"" + fakeAWS + "\"",
		"+host := \"" + fakeHost + "\"",
		"+ip := \"" + fakeIP + "\"",
		"+dir := \"" + fakeUser + "\"",
	}, "\n")

	findings := ScanUnifiedDiff("abcdef1234567890", diff, DefaultPolicy())
	if len(findings) != 4 {
		t.Fatalf("want 4 findings, got %+v", findings)
	}
	for _, f := range findings {
		for _, raw := range []string{fakeAWS, fakeHost, fakeIP, "jdoe"} {
			if strings.Contains(f.Message, raw) {
				t.Fatalf("finding message leaked raw value %q: %+v", raw, f)
			}
		}
	}
}

func TestEvaluatePreflight(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	base := PreflightInput{
		WorkspaceID:     "ukar",
		Branch:          "main",
		HeadSHA:         "1234567",
		PolicySource:    "default",
		Policy:          DefaultPolicy(),
		CleanTree:       true,
		SecSurfaceRan:   true,
		SecSurfaceClean: true,
		CheckedAt:       now,
	}
	pass := EvaluatePreflight(base)
	if pass.Verdict != VerdictPass || pass.ReceiptHash == "" {
		t.Fatalf("want PASS with hash, got %+v", pass)
	}

	dirty := base
	dirty.CleanTree = false
	if EvaluatePreflight(dirty).Verdict != VerdictBlocked {
		t.Fatal("dirty tree must block")
	}

	force := base
	force.ForcePush = true
	if EvaluatePreflight(force).Verdict != VerdictBlocked {
		t.Fatal("force push must block")
	}

	secFail := base
	secFail.SecSurfaceCritHigh = 1
	if EvaluatePreflight(secFail).Verdict != VerdictBlocked {
		t.Fatal("secsurface critical/high fail must block")
	}

	stackFail := base
	stackFail.RequireStackVerify = true
	stackFail.StackRan = true
	stackFail.StackAllVerified = false
	if EvaluatePreflight(stackFail).Verdict != VerdictBlocked {
		t.Fatal("unverified stack must block")
	}

	landerOff := EvaluatePreflight(base)
	if landerOff.Verdict != VerdictPass || landerOff.LanderStatus != "skipped" {
		t.Fatalf("default require_lander=false must skip, got %+v", landerOff)
	}

	landerMissing := base
	landerMissing.Policy.RequireLander = true
	resMissing := EvaluatePreflight(landerMissing)
	if resMissing.Verdict != VerdictBlocked || resMissing.LanderStatus != "fail" {
		t.Fatalf("require_lander=true without verified lander must block, got %+v", resMissing)
	}

	landerErr := base
	landerErr.Policy.RequireLander = true
	landerErr.LanderErr = "db unavailable"
	resErr := EvaluatePreflight(landerErr)
	if resErr.Verdict != VerdictBlocked || resErr.LanderStatus != "error" {
		t.Fatalf("require_lander=true with error must fail closed, got %+v", resErr)
	}

	landerOK := base
	landerOK.Policy.RequireLander = true
	landerOK.LanderChecked = true
	landerOK.LanderVerified = true
	landerOK.LanderID = "lander-1"
	resOK := EvaluatePreflight(landerOK)
	if resOK.Verdict != VerdictPass || resOK.LanderStatus != "pass" || resOK.LanderID != "lander-1" {
		t.Fatalf("require_lander=true with verified lander must pass, got %+v", resOK)
	}
}
