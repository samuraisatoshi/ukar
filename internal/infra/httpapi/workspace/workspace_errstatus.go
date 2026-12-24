package wshttp

import (
	"errors"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// wsErrStatus maps workspace errors to HTTP status codes via sentinel errors.
func wsErrStatus(err error) int {
	if err == nil {
		return http.StatusOK
	}
	if isWorkspaceNotFound(err) {
		return http.StatusNotFound
	}
	if errors.Is(err, workspace.ErrComponentRequiresParent) ||
		errors.Is(err, workspace.ErrParentNotOrchestrator) ||
		errors.Is(err, workspace.ErrSelfParent) ||
		errors.Is(err, workspace.ErrInvalidCardPolicy) {
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}

func isWorkspaceNotFound(err error) bool {
	return errors.Is(err, workspace.ErrNotFound)
}
