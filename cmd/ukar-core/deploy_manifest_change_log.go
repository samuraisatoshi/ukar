package main

import (
	"context"
	"fmt"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// icgManifestChangeLog writes the audit entries of manifest changes to the
// existing audit trail of the graph (table icg_entity_events), on the entity that
// the derivation gives to the service of the env. It adds no table
// (CD-DEPLOY-MANIFEST-SET-SA). The entity need not exist: the trail has no
// foreign key, so a service that was never derived is still audited.
type icgManifestChangeLog struct{ events icg.EventStore }

// newManifestChangeLog returns nil when the store is nil, so the deploy handlers
// refuse a change instead of applying a change that they cannot record.
func newManifestChangeLog(events icg.EventStore) depapp.ManifestChangeLog {
	if events == nil {
		return nil
	}
	return icgManifestChangeLog{events: events}
}

func (l icgManifestChangeLog) RecordManifestChange(ctx context.Context, c depapp.ManifestChange) error {
	_, err := l.events.AppendEvent(ctx, icg.EntityEvent{
		WorkspaceID: c.WorkspaceID,
		EntityID:    icgapp.ManifestEntityID(c.Env, c.Workload, c.Service),
		Op:          icg.EventUpdated,
		Before:      c.Before,
		After:       c.After,
		Actor:       c.Actor,
		Reason:      "manifest " + c.Op,
	})
	if err != nil {
		return fmt.Errorf("manifest change audit %s %s/%s: %w", c.Op, c.Service, c.Env, err)
	}
	return nil
}
