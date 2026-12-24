package deployhttp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// TestManifestDTOAuthMode: auth_mode goes through save and get, and an empty mode adds no key (CD-DEPLOY-LIVE-INGRESS-AUTH).
func TestManifestDTOAuthMode(t *testing.T) {
	m := fromManifestDTO(manifestDTO{Service: "api", AuthMode: "iam"})
	if m.AuthMode != deploy.AuthModeIAM || toManifestDTO(m).AuthMode != "iam" {
		t.Errorf("auth_mode must survive the round trip: %q", m.AuthMode)
	}
	raw, err := json.Marshal(toManifestDTO(deploy.Manifest{Service: "api"}))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), "auth_mode") {
		t.Errorf("an empty auth mode must add no key: %s", raw)
	}
}
