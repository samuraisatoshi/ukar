package deploy

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestAuthModeValidation(t *testing.T) {
	for _, m := range []AuthMode{AuthModeUnknown, AuthModeIAM, AuthModeApp, AuthModePublic} {
		if msg := ValidateAuthMode(m); msg != "" {
			t.Errorf("%q must be valid: %s", m, msg)
		}
	}
	if msg := ValidateAuthMode("none"); !strings.Contains(msg, "auth_mode") {
		t.Errorf("an unknown auth mode must be refused, got %q", msg)
	}
	m := Manifest{Service: "api", AuthMode: "open"}
	found := false
	for _, p := range m.Validate() {
		found = found || strings.Contains(p, "auth_mode")
	}
	if !found {
		t.Errorf("Validate must report a bad auth_mode: %v", m.Validate())
	}
}

// TestNewFieldsKeepTheOldOutputs: a manifest with no auth mode keeps its JSON, and the new live fields
// change neither LiveConfigFields (ICG metadata) nor AuditService (gaps and Ok).
func TestNewFieldsKeepTheOldOutputs(t *testing.T) {
	raw, err := json.Marshal(Manifest{Service: "api"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), "auth_mode") {
		t.Errorf("an empty auth mode must not add a JSON key: %s", raw)
	}
	base := LiveServiceConfig{Found: true, State: LiveStateRead, ServiceAccount: "sa", EnvKeys: []string{"A"}}
	open := base
	open.Exposure, open.PublicInvoker, open.PublicInvokerReason = ExposureInternet, TristateTrue, "iam binding allUsers"
	if !reflect.DeepEqual(LiveConfigFields(base), LiveConfigFields(open)) {
		t.Errorf("LiveConfigFields must not change: %v vs %v", LiveConfigFields(base), LiveConfigFields(open))
	}
	a, b := AuditService("api", []string{"A"}, base), AuditService("api", []string{"A"}, open)
	a.Live, b.Live = LiveServiceConfig{}, LiveServiceConfig{}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("AuditService gaps and notes must not change: %+v vs %+v", a, b)
	}
	var zero LiveServiceConfig
	if zero.PublicInvoker != TristateUnknown || zero.Exposure != ExposureUnknown {
		t.Errorf("the zero value must be unknown")
	}
}

// TestAuthModeSurvivesTheStoreCodec: the repo stores json.Marshal(Manifest), and the patch ops load and save it.
func TestAuthModeSurvivesTheStoreCodec(t *testing.T) {
	raw, err := json.Marshal(Manifest{Service: "api", AuthMode: AuthModeApp})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back Manifest
	if err := json.Unmarshal(raw, &back); err != nil || back.AuthMode != AuthModeApp {
		t.Errorf("auth_mode must survive the store codec: %q, %v", back.AuthMode, err)
	}
}
