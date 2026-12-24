package main

import (
	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// manifestPortsFor builds the ports of the manifest service of one scope
// (CD-DEPLOY-MANIFEST-RETIRE). A nil store gives a nil port, so a retire fails
// closed with ErrRetireNotConfigured and never half-runs.
func manifestPortsFor(deps coreDeps, scope string) depapp.ManifestPorts {
	ports := depapp.ManifestPorts{Manifests: postgres.NewPgDeployManifestRepo(deps.pool, scope)}
	if deps.pool != nil {
		ports.Archive = postgres.NewPgManifestArchive(deps.pool)
	}
	if deps.icgStore != nil {
		ports.Graph = newServiceEntityGraph(deps.icgStore, deps.icgSvcRef)
	}
	if deps.icgEventStore != nil {
		ports.Changes = newManifestChangeLog(deps.icgEventStore)
	}
	return ports
}
