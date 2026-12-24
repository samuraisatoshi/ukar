package workspace

import (
	"context"
	"errors"
)

// ErrUnauthorized is returned when a cross-workspace operation is attempted
// without an established link or ownership relationship.
var ErrUnauthorized = errors.New("workspace: cross-workspace access not authorized")

// Authorizer checks whether one workspace may access another.
// requestorID is the workspace initiating the query; targetID is the workspace
// whose data is requested. Returns true when the request is permitted.
type Authorizer interface {
	IsAuthorized(ctx context.Context, requestorID, targetID string) (bool, error)
}
