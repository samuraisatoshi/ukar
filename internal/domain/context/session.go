package context

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// SessionState represents the lifecycle state of a session.
type SessionState string

const (
	SessionStatePlanning  SessionState = "planning"
	SessionStateWip       SessionState = "wip"
	SessionStateCompleted SessionState = "completed"
	SessionStateCancelled SessionState = "cancelled"
)

// SessionType represents the kind of work being done in a session.
type SessionType string

const (
	SessionTypeCardWork   SessionType = "card-work"
	SessionTypeSprintPlan SessionType = "sprint-plan"
	SessionTypeEpicStart  SessionType = "epic-start"
	SessionTypeGrooming   SessionType = "grooming"
	SessionTypeExploration SessionType = "exploration"
	SessionTypeHotfix     SessionType = "hotfix"
	SessionTypeReview     SessionType = "review"
	SessionTypeOps        SessionType = "ops"
)

// planning also transitions directly to completed: BeginWork() (planning->wip)
// has no production call site anywhere in the codebase, so requiring wip as a
// prerequisite made every session — in every workspace — permanently
// unclosable (CD-CONTEXT-SESSION-FINISH-FSM-GAP). wip/BeginWork() remain
// valid for whoever eventually wires them in; they are just no longer a
// mandatory gate to finish.
var sessionTransitions = map[SessionState][]SessionState{
	SessionStatePlanning:  {SessionStateWip, SessionStateCompleted, SessionStateCancelled},
	SessionStateWip:       {SessionStateCompleted, SessionStateCancelled},
	SessionStateCompleted: {},
	SessionStateCancelled: {},
}

// ErrInvalidTransition is returned when an FSM transition is invalid.
var ErrInvalidTransition = errors.New("context: invalid session state transition")

// ErrSessionNotFound is returned when a session cannot be found.
var ErrSessionNotFound = errors.New("context: session not found")

// Session is the core aggregate for a work session.
type Session struct {
	ID             string       `json:"id"`
	WorkspaceID    string       `json:"workspace_id"`
	Purpose        string       `json:"purpose"`
	State          SessionState `json:"state"`
	AgentName      string       `json:"agent_name"`
	SessionType    SessionType  `json:"session_type"`
	WhereBinding   string       `json:"where_binding"`
	StartedAt      time.Time    `json:"started_at"`
	FinishedAt     *time.Time   `json:"finished_at,omitempty"`
	Summary        string       `json:"summary,omitempty"`
	GitWorkspaceID string       `json:"git_workspace_id,omitempty"`
}


// NewSession constructs a new Session in the planning state.
func NewSession(workspaceID, purpose, agentName string, sessionType SessionType, whereBinding string) (Session, error) {
	if strings.TrimSpace(purpose) == "" {
		return Session{}, errors.New("context: session purpose cannot be empty")
	}
	if strings.TrimSpace(workspaceID) == "" {
		return Session{}, errors.New("context: session workspaceID cannot be empty")
	}
	if sessionType == "" {
		sessionType = SessionTypeCardWork
	}
	if whereBinding == "" {
		whereBinding = "default"
	}
	now := time.Now().UTC()
	id := buildSessionID(workspaceID, now, sessionType, whereBinding)
	return Session{
		ID:           id,
		WorkspaceID:  workspaceID,
		Purpose:      strings.TrimSpace(purpose),
		State:        SessionStatePlanning,
		AgentName:    agentName,
		SessionType:  sessionType,
		WhereBinding: whereBinding,
		StartedAt:    now,
	}, nil
}

// ReconstituteSession rehydrates a Session from persisted data.
func ReconstituteSession(id, workspaceID, purpose string, state SessionState, agentName string,
	sessionType SessionType, whereBinding string, startedAt time.Time,
	finishedAt *time.Time, summary string, gitWorkspaceID string) Session {
	return Session{
		ID:             id,
		WorkspaceID:    workspaceID,
		Purpose:        purpose,
		State:          state,
		AgentName:      agentName,
		SessionType:    sessionType,
		WhereBinding:   whereBinding,
		StartedAt:      startedAt,
		FinishedAt:     finishedAt,
		Summary:        summary,
		GitWorkspaceID: gitWorkspaceID,
	}
}


// BeginWork transitions the session from planning to wip.
func (s *Session) BeginWork() error {
	return s.transitionTo(SessionStateWip)
}

// Finish transitions the session to completed and records a summary.
func (s *Session) Finish(summary string) error {
	if err := s.transitionTo(SessionStateCompleted); err != nil {
		return err
	}
	now := time.Now().UTC()
	s.FinishedAt = &now
	s.Summary = summary
	return nil
}

// Cancel transitions the session to cancelled.
func (s *Session) Cancel() error {
	if err := s.transitionTo(SessionStateCancelled); err != nil {
		return err
	}
	now := time.Now().UTC()
	s.FinishedAt = &now
	return nil
}

// IsActive returns true when the session accepts more work.
func (s *Session) IsActive() bool {
	return s.State == SessionStatePlanning || s.State == SessionStateWip
}

func (s *Session) transitionTo(next SessionState) error {
	allowed := sessionTransitions[s.State]
	for _, a := range allowed {
		if a == next {
			s.State = next
			return nil
		}
	}
	return fmt.Errorf("%w: %q → %q", ErrInvalidTransition, s.State, next)
}

// buildSessionID produces the canonical session ID:
// {WORKSPACE}--{yyyyMMdd_HHmmss_000}-{type}-{where}-open
func buildSessionID(workspaceID string, t time.Time, sessionType SessionType, whereBinding string) string {
	ws := strings.ToUpper(strings.TrimSpace(workspaceID))
	ts := t.Format("20060102_150405_000")
	where := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(whereBinding), " ", "-"))
	return fmt.Sprintf("%s--%s-%s-%s-open", ws, ts, sessionType, where)
}
