package contextownership

import (
	"sync"
	"time"
)

// ownershipKey is the composite map key that scopes ownership to a workspace.
type ownershipKey struct {
	WorkspaceID string
	ContextID   string
}

// ContextOwnershipService manages bounded-context ownership for multi-agent coordination.
// All state is in-memory; it is intentionally ephemeral per process lifetime.
// Records are keyed by (WorkspaceID, ContextID) so that different workspaces are
// fully isolated — the same ContextID may be claimed independently in each workspace.
type ContextOwnershipService struct {
	mu      sync.Mutex
	records map[ownershipKey]*OwnershipRecord
}

// NewContextOwnershipService returns an initialised service.
func NewContextOwnershipService() *ContextOwnershipService {
	return &ContextOwnershipService{records: make(map[ownershipKey]*OwnershipRecord)}
}

// Claim assigns a bounded context to an agent within a specific workspace.
// Rules:
//   - If (workspace, contextID) is unclaimed → always succeeds.
//   - If already claimed by the same agent in the same workspace → succeeds (re-entrancy), force is ignored.
//   - If claimed by a DIFFERENT agent in the same workspace and force is false → OwnershipConflictError.
//   - If claimed by a DIFFERENT agent in the same workspace and force is true → also OwnershipConflictError.
//     force=true does NOT allow stealing ownership from another agent; it is reserved for
//     re-claiming by the same agent (e.g., after a crash/restart). A caller that legitimately
//     needs to evict another agent must first Release through an authorised path.
//   - A claim in workspace WS-A never affects or conflicts with workspace WS-B.
func (s *ContextOwnershipService) Claim(req ClaimRequest) (*OwnershipRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := ownershipKey{WorkspaceID: req.WorkspaceID, ContextID: req.ContextID}
	if existing, ok := s.records[key]; ok && existing.AgentName != req.AgentName {
		// Different agent owns the context in this workspace — reject regardless of force.
		return nil, &OwnershipConflictError{ContextID: req.ContextID, CurrentOwner: existing.AgentName}
	}

	rec := &OwnershipRecord{
		WorkspaceID: req.WorkspaceID,
		ContextID:   req.ContextID,
		AgentName:   req.AgentName,
		ClaimedAt:   time.Now().UTC().Format(time.RFC3339),
		CardID:      req.CardID,
	}
	s.records[key] = rec
	return rec, nil
}

// Release removes the ownership claim for a context within a workspace.
// Returns true if a record was removed.
// Only the claiming agent may release from the correct workspace;
// a different agent or a mismatched workspace returns a conflict error or false respectively.
func (s *ContextOwnershipService) Release(workspaceID, contextID, agentName string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := ownershipKey{WorkspaceID: workspaceID, ContextID: contextID}
	existing, ok := s.records[key]
	if !ok {
		return false, nil
	}
	if existing.AgentName != agentName {
		return false, &OwnershipConflictError{ContextID: contextID, CurrentOwner: existing.AgentName}
	}
	delete(s.records, key)
	return true, nil
}

// List returns all current ownership records belonging to the given workspace.
func (s *ContextOwnershipService) List(workspaceID string) []*OwnershipRecord {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]*OwnershipRecord, 0)
	for k, r := range s.records {
		if k.WorkspaceID == workspaceID {
			out = append(out, r)
		}
	}
	return out
}
