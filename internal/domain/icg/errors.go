package icg

import "errors"

var (
	ErrEntityNotFound           = errors.New("icg: entity not found")
	ErrTypeNotFound             = errors.New("icg: entity type not found")
	ErrRelationTypeNotFound     = errors.New("icg: relation type not found")
	ErrDuplicateEntity          = errors.New("icg: entity already exists with this type/env/name")
	ErrDuplicateEdge            = errors.New("icg: edge already exists")
	ErrInvalidTypeID            = errors.New("icg: unknown type_id")
	ErrInvalidParentID          = errors.New("icg: parent_id references unknown entity")
	ErrIncompatibleRelation     = errors.New("icg: relation type incompatible with from/to entity types")
	ErrCycleDetected            = errors.New("icg: cycle detected in dependency graph")
	ErrGateClosed               = errors.New("icg: gate is closed — resolve compliance violations first")
	ErrChecklistIncomplete      = errors.New("icg: checklist incomplete — call icg_graph-view and icg_compliance-report first")
	ErrSessionIDRequired        = errors.New("icg: X-Ukar-Session-ID header is required")
	ErrAssessmentNotFound       = errors.New("icg: assessment schedule not found for this env")
	ErrTemplateNotFound         = errors.New("icg: no template registered for this entity_type")
	ErrCredentialShapedMetadata = errors.New("icg: metadata contains a credential-shaped value — ICG stores config references, not secrets")
	ErrPlanNotFound             = errors.New("icg: execution plan not found")
	ErrInvalidPlanTransition    = errors.New("icg: invalid execution plan transition")
	ErrPlanVersionConflict      = errors.New("icg: execution plan version conflict — reload and retry")
	ErrInvalidWorkspaceID       = errors.New("icg: workspace_id is required (fail-closed, CD-ICG-WORKSPACE-ID-MANDATORY)")
	ErrEdgeNotFound             = errors.New("icg: edge not found")
	ErrEntityHasLinks           = errors.New("icg: entity still has edges or children")
	ErrReasonRequired           = errors.New("icg: reason is required for a graph correction")
	ErrCorrectionUnavailable    = errors.New("icg: graph correction is not available")
)
