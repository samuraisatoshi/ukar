package depapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// Ports, request, result and errors of the retire of a manifest (CD-DEPLOY-MANIFEST-RETIRE).
// Spec: 11-Domain-Reference/CD-DEPLOY-MANIFEST-RETIRE-spec.

// OpRetire is the op of the audit entry of a retire.
const OpRetire = "retire"

// ErrRetireNotConfigured is returned when a port that the retire needs is not wired. The
// call changes nothing.
var ErrRetireNotConfigured = errors.New("depapp: retire is not configured")

// ArchiveRecord is one row of the archive: the full manifest, as it was stored.
type ArchiveRecord struct {
	WorkspaceID string
	Reason      string
	Actor       string
	Manifest    deploy.Manifest
}

// ManifestArchive is the port of the archive of retired manifests. It keeps the secret
// references as stored and returns the id of the new row. No call changes a row.
type ManifestArchive interface {
	ArchiveManifest(ctx context.Context, rec ArchiveRecord) (string, error)
}

// EntityPreview says which graph entities and which edges a removal would take. EntityID is the first entity
// that exists, or the id that the manifest would have when none exists. EntityIDs holds each entity that exists.
type EntityPreview struct {
	EntityID  string
	Exists    bool
	EntityIDs []string
	EdgeIDs   []string
}

// EntityRemoval says what a removal took. Removed is false when the manifest had no entity.
type EntityRemoval struct {
	EntityID  string
	Removed   bool
	EntityIDs []string
	EdgeIDs   []string
}

// ServiceEntityGraph is the port to the graph entity of a manifest. The workload type decides the entity type.
// The removal gives the reason and the actor to the audit trail of the graph, and keeps the entities of the secrets.
type ServiceEntityGraph interface {
	PreviewServiceEntity(ctx context.Context, workspaceID string, env deploy.Env, service string, workload deploy.WorkloadType) (EntityPreview, error)
	RemoveServiceEntity(ctx context.Context, workspaceID string, env deploy.Env, service string, workload deploy.WorkloadType, reason, actor string) (EntityRemoval, error)
}

// RetireRequest is one call of the retire.
type RetireRequest struct {
	WorkspaceID string
	Service     string
	Env         deploy.Env
	Reason      string
	Actor       string
	DryRun      bool
}

// RetireResult is the answer of a retire. On a dry run the entity and the edges are the
// ones that a real call would remove, and nothing is written.
type RetireResult struct {
	DryRun    bool
	Service   string
	Env       deploy.Env
	Reason    string
	Steps     []deploy.RetireStep
	ArchiveID string
	EntityID  string
	// EntityIDs holds each entity that the call removes (a dry run: would remove). EntityID is the first.
	EntityIDs     []string
	EntityRemoved bool
	EdgeIDs       []string
	AuditRecorded bool
	// AuditErr is set when the audit entry could not be written. The retire stays.
	AuditErr error
}

// RetireError says which step stopped a retire and what is left. Err is the cause.
type RetireError struct {
	Step      deploy.RetireStep
	Service   string
	Env       deploy.Env
	ArchiveID string
	EntityID  string
	// EntityIDs holds each entity that the preview found. The retire may leave any of them.
	EntityIDs []string
	Err       error
}

// Safe is the message for a caller: the step, what is left and the ids, with no cause.
// The cause can hold database details, so the HTTP layer sends Safe and logs Error.
func (e *RetireError) Safe() string {
	head := fmt.Sprintf("retire %s/%s stopped at step %s", e.Service, e.Env, e.Step)
	switch e.Step {
	case deploy.RetireStepArchive:
		return head + ": nothing was changed"
	case deploy.RetireStepDeleteManifest:
		return fmt.Sprintf("%s: the manifest stays and the archive row %s stays", head, e.ArchiveID)
	case deploy.RetireStepRemoveEntity:
		return fmt.Sprintf("%s: the manifest is gone and the archive row %s stays, so remove %s with icg_entity-delete",
			head, e.ArchiveID, e.leftOver())
	}
	return head
}

// leftOver names what the retire may leave in the graph: the one entity, or each entity that the preview found.
func (e *RetireError) leftOver() string {
	if len(e.EntityIDs) > 1 {
		return "the entities " + strings.Join(e.EntityIDs, ", ")
	}
	return "the entity " + e.EntityID
}

func (e *RetireError) Error() string { return fmt.Sprintf("depapp: %s: %v", e.Safe(), e.Err) }

func (e *RetireError) Unwrap() error { return e.Err }

// retireAudit is the shape of After in the audit entry of a retire.
type retireAudit struct {
	ArchiveID string `json:"archive_id"`
	Reason    string `json:"reason"`
}

// RetireChangeRecord builds the audit entry of a retire. Before holds the masked copy of
// the manifest and After holds the archive id and the reason. It never holds a raw reference.
func RetireChangeRecord(workspaceID string, m deploy.Manifest, archiveID, reason, actor string) (ManifestChange, error) {
	before, err := json.Marshal(deploy.MaskedManifest(m))
	if err != nil {
		return ManifestChange{}, fmt.Errorf("depapp: encode the masked manifest: %w", err)
	}
	after, err := json.Marshal(retireAudit{ArchiveID: archiveID, Reason: reason})
	if err != nil {
		return ManifestChange{}, fmt.Errorf("depapp: encode the retire audit: %w", err)
	}
	return ManifestChange{
		WorkspaceID: workspaceID, Service: m.Service, Env: string(m.Env), Op: OpRetire,
		Before: before, After: after, Actor: actor, Workload: string(m.WorkloadType),
	}, nil
}
