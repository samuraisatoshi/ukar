package tipiti

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/portability"
)

// Mount is implemented in CD-WSP-03 (mount.go).
func (a *CLIAdapter) Mount(_ context.Context, _ string, _ portability.MountOpts) (portability.MountedArchive, error) {
	return nil, fmt.Errorf("%w: mount not implemented yet", portability.ErrMountFailed)
}

