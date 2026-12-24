package deployhttp

// cd717_deploy_test.go — CD-717 errmap tests for deploy package.

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

func TestDeployErr_NotFoundSentinel_Returns404(t *testing.T) {
	got := deployErr(fmt.Errorf("wrap: %w", deploy.ErrNotFound))
	if got != http.StatusNotFound {
		t.Fatalf("want 404, got %d", got)
	}
}

func TestDeployErr_GenericError_Returns500(t *testing.T) {
	got := deployErr(errors.New("generic io error"))
	if got != http.StatusInternalServerError {
		t.Fatalf("want 500, got %d", got)
	}
}

// CD-1187: a provider-read failure (e.g. gcloud auth/reauth) must map to 422 so
// the actionable detail crosses the wire instead of being masked as a 500.
func TestDeployErr_ProviderReadFailed_Returns422(t *testing.T) {
	wrapped := fmt.Errorf("gcp: describe web-portal: %w (reauth required): %w",
		deploy.ErrProviderReadFailed, errors.New("exit status 1"))
	got := deployErr(wrapped)
	if got != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d", got)
	}
}
