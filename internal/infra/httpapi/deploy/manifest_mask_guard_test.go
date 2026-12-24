package deployhttp

// CD-DEPLOY-MANIFEST-SET-SA: deploy.manifest-save answers 422 when a secret env
// var holds the mask, because manifest-get masks every secret value and a save of
// its output would replace the real references with the mask.

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

func saveBody(envVars string) string {
	return `{"manifest":{"service":"api","env":"dev","env_vars":[` + envVars + `]}}`
}

func TestManifestSave_RefusesAMaskedSecret(t *testing.T) {
	spy := &saveSpyManifestSvc{}
	w := postManifestSave(t, spy, saveBody(
		`{"key":"DB_PASS","value":"***","secret":true},{"key":"API_KEY","value":"real-ref:2","secret":true},{"key":"TOKEN","value":"***","secret":true}`))
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d (body=%s)", w.Code, w.Body.String())
	}
	if spy.saved != nil {
		t.Fatal("Save must NOT be called when a secret env var holds the mask")
	}
	body := w.Body.String()
	for _, want := range []string{"DB_PASS", "TOKEN", "holds the mask", "as ***", "deploy.manifest-patch"} {
		if !strings.Contains(body, want) {
			t.Errorf("422 body must name %q; got %s", want, body)
		}
	}
	if strings.Contains(body, "API_KEY") || strings.Contains(body, "real-ref") {
		t.Errorf("422 body must name only the masked keys and no value; got %s", body)
	}
}

func TestManifestSave_AllowsRealSecretReferencesAndPlainLiterals(t *testing.T) {
	for name, vars := range map[string]string{
		"real reference": `{"key":"DB_PASS","value":"db-pass:3","secret":true}`,
		"empty secret":   `{"key":"DB_PASS","value":"","secret":true}`,
		"plain literal":  `{"key":"NOTE","value":"***","secret":false}`,
		"no env vars":    ``,
	} {
		t.Run(name, func(t *testing.T) {
			spy := &saveSpyManifestSvc{}
			w := postManifestSave(t, spy, saveBody(vars))
			if w.Code != http.StatusOK {
				t.Fatalf("want 200, got %d (body=%s)", w.Code, w.Body.String())
			}
			if spy.saved == nil {
				t.Fatal("Save must be called")
			}
		})
	}
}

// The guard names at most maskGuardMaxKeys keys and counts the rest.
func TestMaskedSecretText_CapsTheKeyList(t *testing.T) {
	keys := make([]string, 0, maskGuardMaxKeys+3)
	for i := 0; i < maskGuardMaxKeys+3; i++ {
		keys = append(keys, fmt.Sprintf("KEY_%02d", i))
	}
	text := maskedSecretText(keys)
	if !strings.Contains(text, "KEY_09") || strings.Contains(text, "KEY_10") {
		t.Errorf("the text must name the first %d keys only: %s", maskGuardMaxKeys, text)
	}
	if !strings.Contains(text, " and 3 more") {
		t.Errorf("the text must count the 3 keys left out: %s", text)
	}
	if short := maskedSecretText(keys[:2]); strings.Contains(short, "more") {
		t.Errorf("a short list needs no count: %s", short)
	}
}

// A list of exactly the cap needs no count: nothing is left out.
func TestMaskedSecretText_NoCountAtTheCap(t *testing.T) {
	keys := make([]string, maskGuardMaxKeys)
	for i := range keys {
		keys[i] = fmt.Sprintf("KEY_%02d", i)
	}
	text := maskedSecretText(keys)
	if strings.Contains(text, "more") || !strings.Contains(text, "KEY_09") {
		t.Errorf("a list of %d keys must be named in full, with no count: %s", maskGuardMaxKeys, text)
	}
}

// The guard is not part of the validation of the manifest: a stored manifest that
// holds the mask stays valid, so the patch ops can still edit it.
func TestMaskGuardIsNotPartOfManifestValidation(t *testing.T) {
	m, err := deploy.NewManifest("api", deploy.EnvDev, "", nil,
		[]deploy.EnvVar{{Key: "DB_PASS", Value: "***", Secret: true}}, nil, nil, nil, nil, deploy.NetworkSpec{}, deploy.WorkloadSpec{}, false)
	if err != nil {
		t.Fatalf("NewManifest: %v", err)
	}
	if problems := m.Validate(); len(problems) != 0 {
		t.Fatalf("a manifest that holds the mask must stay valid; got %v", problems)
	}
}
