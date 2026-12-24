package deployhttp

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/shared"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// maskGuardMaxKeys caps the env var keys that the 422 text names.
const maskGuardMaxKeys = 10

// refuseMaskedSecrets is the guard of the save path (CD-DEPLOY-MANIFEST-SET-SA).
// The tool manifest-get masks every secret env var value, so a save of its
// output would replace the real references with the mask. The guard answers
// HTTP 422 and returns true when a secret env var of m holds the mask. It
// names the keys and never a value.
//
// The guard lives on the inbound save only. Manifest.Validate and the patch ops
// do not use it: a manifest that holds the mask today must stay readable and
// patchable, and a patch op loads the stored manifest, so it cannot write the
// mask.
func refuseMaskedSecrets(w http.ResponseWriter, m deploy.Manifest) bool {
	keys := deploy.MaskedSecretKeys(m.EnvVars)
	if len(keys) == 0 {
		return false
	}
	httputil.WriteError(w, http.StatusUnprocessableEntity, maskedSecretText(keys))
	return true
}

// maskedSecretText builds the 422 text: the sentinel, the keys, and the way out.
func maskedSecretText(keys []string) string {
	shown, more := keys, ""
	if len(keys) > maskGuardMaxKeys {
		shown = keys[:maskGuardMaxKeys]
		more = fmt.Sprintf(" and %d more", len(keys)-maskGuardMaxKeys)
	}
	return fmt.Sprintf("%v: %s%s. The tool manifest-get masks secret values as %s, so its output holds no real reference. Do not save it. Edit the manifest with deploy.manifest-patch.",
		deploy.ErrMaskedSecret, strings.Join(shown, ", "), more, shared.MaskedValue)
}
