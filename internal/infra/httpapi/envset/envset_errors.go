package envsethttp

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/app/envset"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// envsetStatus maps an envset application error kind to an HTTP status code.
// All envset handlers funnel errors through here so the status contract lives
// in one place and the application layer stays transport-agnostic.
func envsetStatus(err error) int {
	switch envset.KindOf(err) {
	case envset.KindInvalid:
		return http.StatusBadRequest
	case envset.KindNotFound:
		return http.StatusNotFound
	case envset.KindConflict:
		return http.StatusConflict
	case envset.KindUnprocessable:
		return http.StatusUnprocessableEntity
	default:
		return http.StatusInternalServerError
	}
}

// writeEnvsetError renders an envset service error with its mapped status.
func writeEnvsetError(w http.ResponseWriter, err error) {
	httputil.WriteError(w, envsetStatus(err), err.Error())
}
