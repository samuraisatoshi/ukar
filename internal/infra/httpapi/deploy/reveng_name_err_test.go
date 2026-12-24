package deployhttp

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// Runtime-name errors reach the caller as 422 with the reason, not a masked 500.
func TestDeployErr_RuntimeNameErrorsAre422(t *testing.T) {
	cases := map[string]error{
		"naming lookup failure": fmt.Errorf("depapp: runtime naming: %w: %w", deploy.ErrProviderReadFailed, errors.New("workspace ORCH lookup failed")),
		"invalid runtime name":  fmt.Errorf("depapp: service api: runtime name from manifest runtime_name: %w", deploy.ValidateRuntimeName("--x")),
	}
	for name, err := range cases {
		t.Run(name, func(t *testing.T) {
			if got := deployErr(err); got != http.StatusUnprocessableEntity {
				t.Fatalf("deployErr = %d, want 422: %v", got, err)
			}
		})
	}
}
