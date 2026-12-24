package icg

// Snapshot is a self-contained, point-in-time export of one env's ICG state —
// the backup/disaster-recovery unit (CD-ICG-SNAPSHOT-EXPORT-RESTORE). It
// deliberately duplicates the global catalogs (EntityTypes/RelationTypes/
// Policies/Templates) into every env's snapshot rather than normalizing them
// out: a single file must be enough to reconstruct the env even if nothing
// else survives in Postgres. Not a replacement for EntityEvent (the audit
// trail) — that stays append-only and out of scope here.
type Snapshot struct {
	Env         string `json:"env"`
	WorkspaceID string `json:"workspace_id"`
	GeneratedAt string `json:"generated_at"`

	EntityTypes   []EntityType   `json:"entity_types"`
	RelationTypes []RelationType `json:"relation_types"`
	Policies      []Policy       `json:"policies"`
	Templates     []Template     `json:"templates"`

	Entities    []Entity     `json:"entities"`
	Edges       []Edge       `json:"edges"`
	Assessments []Assessment `json:"assessments"`
	Gates       []Gate       `json:"gates"`
}

// PublishResult is what publishing a Snapshot to git produced. Defined here
// (not in the infra package that implements the publish) so both the
// application-layer SnapshotPublisher port and its infra adapter can share
// one type without an app→infra or infra→app import.
type PublishResult struct {
	Path      string `json:"path"`       // snapshot file path, relative to the repo root
	Branch    string `json:"branch"`     // git branch the commit landed on
	CommitSHA string `json:"commit_sha"` // local commit SHA (valid even if the push itself failed)
}
