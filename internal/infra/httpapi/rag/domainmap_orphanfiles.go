package raghttp

// domainmap_orphanfiles.go — composition of the orphan-file source the rag-index run uses to
// skip entities (CD-RAGINDEX-ROOT-SCOPED-PRUNE, Decision 1). It shares the root and directory
// lookups of the prune endpoint, so index and prune agree on what is orphaned.

import (
	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// NewOrphanFileSource composes the service whose RemovableOrphanFiles tells the index which
// files only removable orphan layers own. stamps reads the layers with their analysis time;
// roots or wsRepo being nil makes the source fail with dmapp.ErrOrphanScopeUnavailable rather
// than answer "nothing is orphaned".
func NewOrphanFileSource(
	scopes domainmap.ScopeStateRepo,
	stamps domainmap.ScopeStampReader,
	roots *dmapp.DomainRootService,
	wsRepo wsdomain.WorkspaceRepository,
	pruner domainmap.OrphanScopePruner,
) *dmapp.OrphanScopeService {
	svc := dmapp.NewOrphanScopeService(scopes, rootsLister(roots), workspaceDirLookup(wsRepo), canonicalDir, pruner)
	svc.SetScopeStampReader(stamps)
	return svc
}
