package icgapp

import (
	"strings"
	"testing"
)

// CD-ICG-DEPLOY-SCRIPT-GEN-NO-PLAN-GUARD: both generators used to apply
// terraform directly (auto-approve / a plan file that only existed for
// env=="prod"), with no real review gate outside prod. These tests guard
// against regressing to that for any non-prod env.

func TestBuildShellScript_NonProdEnv_PlansBeforeApplying(t *testing.T) {
	script := buildShellScript("staging")

	if !strings.Contains(script, `terraform plan -no-color -var="gcp_project_id=${GCP_PROJECT_ID}" -out=tfplan`) {
		t.Fatalf("shell script for non-prod env must always save a plan before applying:\n%s", script)
	}
	if !strings.Contains(script, "terraform apply tfplan") {
		t.Fatalf("shell script must apply the saved plan file, not a bare apply:\n%s", script)
	}
	if strings.Contains(script, "terraform apply -auto-approve") {
		t.Fatalf("shell script must never auto-approve an apply with no saved, reviewed plan:\n%s", script)
	}
	if !strings.Contains(script, `read -r -p "Apply this plan?`) {
		t.Fatalf("shell script must ask for explicit human confirmation before applying:\n%s", script)
	}
}

func TestBuildShellScript_Prod_KeepsAutomaticDestroyGuard(t *testing.T) {
	script := buildShellScript("prod")

	if !strings.Contains(script, "destroy detected in prod") {
		t.Fatalf("prod must keep the automatic destroy-guard on top of human confirmation:\n%s", script)
	}
	// prod still gets the same human confirmation as every other env — the
	// destroy-guard is an extra layer, not a replacement.
	if !strings.Contains(script, `read -r -p "Apply this plan?`) {
		t.Fatalf("prod must still ask for explicit human confirmation, same as any other env:\n%s", script)
	}
}

func TestBuildCloudBuildYAML_NonProdEnv_GeneratesPlanFileBeforeApply(t *testing.T) {
	yaml := buildCloudBuildYAML("staging")

	if !strings.Contains(yaml, `terraform plan -no-color -var="gcp_project_id=${_GCP_PROJECT_ID}" -out=${_ENV}.tfplan`) {
		t.Fatalf("cloudbuild pipeline for non-prod env must always generate the plan file referenced by apply — this used to only happen for env==\"prod\", breaking every other env:\n%s", yaml)
	}
	if !strings.Contains(yaml, "args: ['apply', '-auto-approve', '${_ENV}.tfplan']") {
		t.Fatalf("cloudbuild apply step must reference the plan file generated above:\n%s", yaml)
	}
	if !strings.Contains(yaml, "to destroy") {
		t.Fatalf("cloudbuild pipeline must keep the destroy-guard for every env (no human in the loop to confirm otherwise):\n%s", yaml)
	}
}

func TestBuildCloudBuildYAML_Prod_StillHasDestroyGuard(t *testing.T) {
	yaml := buildCloudBuildYAML("prod")

	if !strings.Contains(yaml, `terraform plan -no-color -var="gcp_project_id=${_GCP_PROJECT_ID}" -out=${_ENV}.tfplan`) {
		t.Fatalf("prod must also generate the plan file before apply:\n%s", yaml)
	}
	if !strings.Contains(yaml, "to destroy") {
		t.Fatalf("prod must keep the destroy-guard:\n%s", yaml)
	}
}
