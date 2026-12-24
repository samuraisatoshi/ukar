package azuredevops

import (
	"encoding/base64"
	"strings"
	"testing"
)

// CD-086: maskPAT must redact both the raw PAT and the base64(":"+pat) form
// actually sent in the Authorization header (an upstream proxy could echo it).
func TestMaskPAT_MasksRawAndBase64(t *testing.T) {
	t.Setenv(patEnvVar, "SUPERSECRETPAT")
	s, err := NewAzureDevOpsSync(Config{Org: "example-org", Project: "my-project"}, ok200())
	if err != nil {
		t.Fatalf("NewAzureDevOpsSync: %v", err)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(":SUPERSECRETPAT"))
	in := "request failed; raw=SUPERSECRETPAT header=Basic " + encoded

	out := s.maskPAT(in)
	if strings.Contains(out, "SUPERSECRETPAT") {
		t.Errorf("raw PAT leaked: %s", out)
	}
	if strings.Contains(out, encoded) {
		t.Errorf("base64-encoded credential leaked: %s", out)
	}
}
