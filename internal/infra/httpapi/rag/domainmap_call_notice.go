package raghttp

// domainmap_call_notice.go — the notice that an empty who-calls answer is not proof of no callers
// (CD-DOMAINMAP-CROSS-FILE-CALL-CONFORMANCE; vault 12-Scope-Docs/CD-DOMAINMAP-CROSS-FILE-CALL-CONFORMANCE.md).

import (
	"context"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// analyzeResp is the analyze answer: the snapshot, plus a notice when a language of the workspace's
// roots does not resolve calls across files.
type analyzeResp struct {
	domainmap.Snapshot
	Notice string `json:"notice,omitempty"`
}

// callNoticeFor returns "" when there is nothing to say, or when the registry is not wired.
func callNoticeFor(ctx context.Context, svc *dmapp.DomainRootService, workspaceID string) string {
	if svc == nil {
		return ""
	}
	return svc.CallResolutionNotice(ctx, workspaceID)
}
