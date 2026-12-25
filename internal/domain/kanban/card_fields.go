package kanban

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Field-ops sentinels. All returned by GetField, SetCardField, ArrayAdd, or
// ArrayRemove; mapped to HTTP 400 by the infrastructure layer.
var (
	// ErrFieldNotWritable is returned when a caller attempts to set a field
	// that is not in the writable allowlist.
	ErrFieldNotWritable = errors.New("kanban: field is not writable")

	// ErrFieldNotFound is returned when a key path does not resolve to a
	// known field on the Card.
	ErrFieldNotFound = errors.New("kanban: field path not found")

	// ErrInvalidFieldPath is returned when a key path is malformed (e.g.
	// unclosed bracket, non-integer index, or unexpected sub-field).
	ErrInvalidFieldPath = errors.New("kanban: invalid field path")

	// ErrArrayNotSupported is returned when an array operation targets a
	// field that is not a supported array. Currently only "ac" is supported.
	ErrArrayNotSupported = errors.New("kanban: unsupported array (supported: ac)")

	// ErrInvalidArrayOp is returned when the requested operation is not one
	// of the supported ops (add, remove).
	ErrInvalidArrayOp = errors.New("kanban: invalid array op (supported: add, remove)")

	// ErrIndexOutOfRange is returned when a get/remove index is out of bounds
	// for the targeted array.
	ErrIndexOutOfRange = errors.New("kanban: array index out of range")

	// ErrUnknownLens is returned when card transpilation is requested with a
	// lens name outside the supported set (core, grooming, handoff, git).
	ErrUnknownLens = errors.New("kanban: unknown lens (supported: core, grooming, handoff, git)")
)

// GatesEvidencePath matches "gates[N].evidence" write paths. Exported so the
// application layer can detect gate paths and delegate them to GateRepo
// without any cross-package regex duplication.
var GatesEvidencePath = regexp.MustCompile(`^gates\[(\d+)\]\.evidence$`)

// acMetPath matches "ac[N].met" read/write paths.
var acMetPath = regexp.MustCompile(`^ac\[(\d+)\]\.met$`)

// acDescPath matches "ac[N].description" read-only paths.
var acDescPath = regexp.MustCompile(`^ac\[(\d+)\]\.description$`)

// writableScalarPaths is the allowlist for scalar card fields that may be
// written via SetCardField.
var writableScalarPaths = map[string]bool{
	"priority":            true,
	"description":         true,
	"title":               true,
	"target_workspace_id": true,
	"sprint_id":           true,
	"sprintId":            true,
}

// metadataPath matches "metadata.<key>" read/write paths (flat string values).
var metadataPath = regexp.MustCompile(`^metadata\.[A-Za-z0-9_.\-]+$`)

var reservedGovernanceMetadata = map[string]bool{
	"formal_drift_waived":     true,
	"playbook_strict":         true,
	"risk_tier":               true,
	"derived_rule_refs":       true,
	"judge_verified_by":       true,
	"ontology.rule_refs":      true,
	"ontology.invariant_refs": true,
}

// IsReservedMetadataKey reports whether a metadata key is controlled strictly
// by server-side governance gates or independent human/judge flows (ADR-018).
func IsReservedMetadataKey(key string) bool {
	return reservedGovernanceMetadata[strings.ToLower(strings.TrimSpace(key))]
}

// IsWritablePath reports whether key is in the complete write allowlist
// (scalars + ac[N].met + gates[N].evidence + non-reserved metadata.*).
func IsWritablePath(key string) bool {
	if writableScalarPaths[key] {
		return true
	}
	if acMetPath.MatchString(key) || GatesEvidencePath.MatchString(key) {
		return true
	}
	if metadataPath.MatchString(key) {
		return !IsReservedMetadataKey(MetadataKey(key))
	}
	return false
}

// IsMetadataPath reports whether key is a metadata.* path.
func IsMetadataPath(key string) bool {
	return metadataPath.MatchString(key)
}

// MetadataKey extracts the bare key from a "metadata.<key>" path.
func MetadataKey(path string) string {
	return strings.TrimPrefix(path, "metadata.")
}

// GetField resolves key to the corresponding value on card.
//
// Supported paths:
//
//	id, title, description, status, priority, epic_id, sprint_id, agent,
//	scope_doc, git_phase, branch, ac[N].met, ac[N].description
//
// Returns ErrIndexOutOfRange for out-of-bounds ac indices, and ErrFieldNotFound
// for any unrecognised path.
func GetField(card Card, key string) (interface{}, error) {
	switch key {
	case "id":
		return card.ID, nil
	case "title":
		return card.Title, nil
	case "description":
		return card.Description, nil
	case "status":
		return string(card.Status), nil
	case "priority":
		return string(card.Priority), nil
	case "epic_id", "epicId":
		return card.EpicID, nil
	case "sprint_id", "sprintId":
		return card.SprintID, nil
	case "agent":
		return card.Agent, nil
	case "scope_doc", "scopeDoc":
		return card.ScopeDoc, nil
	case "git_phase", "gitPhase":
		return string(card.GitPhase), nil
	case "branch":
		return card.Branch, nil
	case "target_workspace_id":
		return card.TargetWorkspaceID, nil
	}
	if m := acMetPath.FindStringSubmatch(key); m != nil {
		n, _ := strconv.Atoi(m[1])
		if n < 0 || n >= len(card.Criteria) {
			return nil, ErrIndexOutOfRange
		}
		return card.Criteria[n].Met, nil
	}
	if m := acDescPath.FindStringSubmatch(key); m != nil {
		n, _ := strconv.Atoi(m[1])
		if n < 0 || n >= len(card.Criteria) {
			return nil, ErrIndexOutOfRange
		}
		return card.Criteria[n].Description, nil
	}
	return nil, fmt.Errorf("%w: %s", ErrFieldNotFound, key)
}

// SetCardField applies rawValue to the writable scalar or ac[N].met path on
// card. gates[N].evidence paths are explicitly rejected here — they are
// handled at the application layer via GateRepo (see CardService.FieldSet).
//
// Returns ErrFieldNotWritable, ErrInvalidFieldPath, ErrIndexOutOfRange, or
// domain sentinels such as ErrEmptyTitle / ErrInvalidPriority on bad values.
func SetCardField(card *Card, key, rawValue string) error {
	switch key {
	case "title":
		if strings.TrimSpace(rawValue) == "" {
			return ErrEmptyTitle
		}
		card.Title = rawValue
		return nil
	case "description":
		card.Description = rawValue
		return nil
	case "priority":
		p := Priority(rawValue)
		if !p.Valid() {
			return ErrInvalidPriority
		}
		card.Priority = p
		return nil
	case "target_workspace_id":
		card.TargetWorkspaceID = rawValue
		return nil
	case "sprint_id", "sprintId":
		// The ErrSprintFrozen invariant is enforced by CardService.FieldSet
		// (checkSprintFreeze) before this is reached — this layer just writes.
		card.SprintID = rawValue
		return nil
	}

	if m := acMetPath.FindStringSubmatch(key); m != nil {
		n, _ := strconv.Atoi(m[1])
		if n < 0 || n >= len(card.Criteria) {
			return ErrIndexOutOfRange
		}
		switch strings.ToLower(rawValue) {
		case "true", "1":
			card.Criteria[n].Met = true
		case "false", "0":
			card.Criteria[n].Met = false
		default:
			return fmt.Errorf("%w: ac[N].met requires true or false, got %q", ErrInvalidFieldPath, rawValue)
		}
		return nil
	}
	if GatesEvidencePath.MatchString(key) {
		return fmt.Errorf("%w: gates[N].evidence must be written via CardService.FieldSet", ErrFieldNotWritable)
	}
	return fmt.Errorf("%w: %s", ErrFieldNotWritable, key)
}

// ArrayAdd appends value as a new Criterion to the "ac" array on card.
// Returns ErrArrayNotSupported for any array other than "ac", and
// ErrInvalidFieldPath when value is empty.
func ArrayAdd(card *Card, array, value string) error {
	if array != "ac" {
		return fmt.Errorf("%w: %s", ErrArrayNotSupported, array)
	}
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%w: ac value must not be empty", ErrInvalidFieldPath)
	}
	card.Criteria = append(card.Criteria, Criterion{Description: value})
	return nil
}

// ArrayRemove removes the element at index from the "ac" array on card.
// Returns ErrArrayNotSupported for any array other than "ac", and
// ErrIndexOutOfRange when index is out of bounds.
func ArrayRemove(card *Card, array string, index int) error {
	if array != "ac" {
		return fmt.Errorf("%w: %s", ErrArrayNotSupported, array)
	}
	if index < 0 || index >= len(card.Criteria) {
		return ErrIndexOutOfRange
	}
	card.Criteria = append(card.Criteria[:index], card.Criteria[index+1:]...)
	return nil
}
