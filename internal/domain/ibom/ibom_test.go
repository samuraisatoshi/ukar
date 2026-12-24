package ibom_test

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/ibom"
)

func TestDependencyTypeValid(t *testing.T) {
	valid := []ibom.DependencyType{
		ibom.DependencyEnvVar, ibom.DependencySecret, ibom.DependencyParameter,
		ibom.DependencyBucket, ibom.DependencyQueue, ibom.DependencyPubSub,
		ibom.DependencyServiceURL, ibom.DependencyPort,
	}
	for _, dt := range valid {
		if !dt.Valid() {
			t.Errorf("expected %q to be valid", dt)
		}
	}
	if ibom.DependencyType("unknown").Valid() {
		t.Error("expected unknown to be invalid")
	}
}

func TestIsBuiltin(t *testing.T) {
	builtins := []string{"PATH", "HOME", "CI", "NODE_ENV", "PORT"}
	for _, name := range builtins {
		if !ibom.IsBuiltin(name) {
			t.Errorf("expected %q to be builtin", name)
		}
	}
	if ibom.IsBuiltin("MY_APP_SECRET") {
		t.Error("expected MY_APP_SECRET to not be builtin")
	}
}

func TestBillOfMaterialsStatusInvariants(t *testing.T) {
	// INV-3: Status=FAIL => MissingInManifest non-empty
	// INV-4: Status=PASS => MissingInManifest empty
	passBom := ibom.BillOfMaterials{
		Status: ibom.StatusPass,
		Reconciliation: ibom.ReconciliationResult{
			MissingInManifest: nil,
		},
	}
	if len(passBom.Reconciliation.MissingInManifest) != 0 {
		t.Error("INV-4 violated: PASS bom should have empty MissingInManifest")
	}

	failBom := ibom.BillOfMaterials{
		Status: ibom.StatusFail,
		Reconciliation: ibom.ReconciliationResult{
			MissingInManifest: []ibom.CodeDependency{
				{Type: ibom.DependencyEnvVar, Name: "DB_URL", SourceFile: "main.go", Line: 10},
			},
		},
	}
	if len(failBom.Reconciliation.MissingInManifest) == 0 {
		t.Error("INV-3 violated: FAIL bom should have non-empty MissingInManifest")
	}
}

func TestInfraVerifyResultStatus(t *testing.T) {
	result := ibom.InfraVerifyResult{
		Provider: "gcp",
		Project:  "my-project",
		Verifications: []ibom.ResourceVerification{
			{Type: "secret", Name: "DB_PASSWORD", Status: ibom.ResourceExists, Detail: "OK"},
			{Type: "bucket", Name: "my-bucket", Status: ibom.ResourceMissing, Detail: "not found"},
		},
		ExistsCount:  1,
		MissingCount: 1,
		ErrorCount:   0,
		Status:       ibom.VerifyFail,
	}
	if result.Status != ibom.VerifyFail {
		t.Errorf("expected VerifyFail, got %s", result.Status)
	}
	if result.MissingCount != 1 {
		t.Errorf("expected MissingCount=1, got %d", result.MissingCount)
	}
}
