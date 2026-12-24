// Package mcphttp serves MCP 2025-03-26 over Streamable HTTP directly from ukar-core.
package mcphttp

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// Session tracks per-client MCP Streamable HTTP session state.
type Session struct {
	ID                  string
	Profile             string
	WorkspaceID         string
	KeyID               string
	ToolStyle           string
	ClientSupportsRoots bool
	CreatedAt           time.Time
	LastSeenAt          time.Time
}

// Default session bounds prevent unbounded memory growth when clients skip DELETE.
const (
	DefaultSessionTTL = 2 * time.Hour
	DefaultMaxSessions = 1024
)

// SessionStore holds active MCP sessions with concurrency safety and bounds.
type SessionStore struct {
	mu          sync.RWMutex
	clock       func() time.Time
	TTL         time.Duration
	MaxSessions int
	sessions    map[string]*Session
}

// NewSessionStore constructs an empty SessionStore with default TTL and cap.
func NewSessionStore(clock func() time.Time) *SessionStore {
	if clock == nil {
		clock = time.Now
	}
	return &SessionStore{
		clock:       clock,
		TTL:         DefaultSessionTTL,
		MaxSessions: DefaultMaxSessions,
		sessions:    make(map[string]*Session),
	}
}

// Create inserts a new unkeyed session for profile and returns a copy.
func (s *SessionStore) Create(profile, workspaceID string, supportsRoots bool) Session {
	return s.CreateWithKey(profile, workspaceID, "", supportsRoots)
}

// CreateWithKey inserts a new session bound to keyID (empty for loopback/admin)
// and returns a copy. It evicts expired sessions and removes the
// least-recently-seen session at capacity.
func (s *SessionStore) CreateWithKey(profile, workspaceID, keyID string, supportsRoots bool) Session {
	now := s.clock().UTC()
	sess := &Session{
		ID:                  newSessionID(),
		Profile:             profile,
		WorkspaceID:         workspaceID,
		KeyID:               keyID,
		ClientSupportsRoots: supportsRoots,
		CreatedAt:           now,
		LastSeenAt:          now,
	}
	s.mu.Lock()
	s.evictExpiredLocked(now)
	for s.MaxSessions > 0 && len(s.sessions) >= s.MaxSessions {
		s.evictOldestLocked()
	}
	s.sessions[sess.ID] = sess
	s.mu.Unlock()
	return *sess
}

// Get returns a snapshot of session id and refreshes LastSeenAt.
// Expired sessions are evicted and reported as missing.
func (s *SessionStore) Get(id string) (Session, bool) {
	if id == "" {
		return Session{}, false
	}
	now := s.clock().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return Session{}, false
	}
	if s.TTL > 0 && now.Sub(sess.LastSeenAt) > s.TTL {
		delete(s.sessions, id)
		return Session{}, false
	}
	sess.LastSeenAt = now
	return *sess, true
}

// GetIfAuthorized returns a snapshot of session id and refreshes LastSeenAt
// only when it belongs to profile and passes allow (when non-nil).
func (s *SessionStore) GetIfAuthorized(id, profile string, allow func(Session) bool) (Session, bool) {
	if id == "" {
		return Session{}, false
	}
	now := s.clock().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return Session{}, false
	}
	if s.TTL > 0 && now.Sub(sess.LastSeenAt) > s.TTL {
		delete(s.sessions, id)
		return Session{}, false
	}
	if sess.Profile != profile || (allow != nil && !allow(*sess)) {
		return Session{}, false
	}
	sess.LastSeenAt = now
	return *sess, true
}

// SetToolStyle updates the preferred tool naming style bound to session id.
func (s *SessionStore) SetToolStyle(id, style string) {
	if id == "" || style == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.sessions[id]; ok {
		sess.ToolStyle = style
		sess.LastSeenAt = s.clock().UTC()
	}
}

// SetWorkspace updates the cached workspace bound to session id.
func (s *SessionStore) SetWorkspace(id, workspaceID string) {
	if id == "" || workspaceID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.sessions[id]; ok {
		sess.WorkspaceID = workspaceID
		sess.LastSeenAt = s.clock().UTC()
	}
}

// Delete removes session id. Returns true if it existed.
func (s *SessionStore) Delete(id string) bool {
	if id == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sessions[id]; !ok {
		return false
	}
	delete(s.sessions, id)
	return true
}

// DeleteIfProfile removes session id only when it belongs to profile.
func (s *SessionStore) DeleteIfProfile(id, profile string) bool {
	return s.DeleteIfAuthorized(id, profile, nil)
}

// DeleteIfAuthorized atomically removes session id only when it belongs to
// profile and passes allow (when non-nil).
func (s *SessionStore) DeleteIfAuthorized(id, profile string, allow func(Session) bool) bool {
	if id == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok || sess.Profile != profile {
		return false
	}
	if allow != nil && !allow(*sess) {
		return false
	}
	delete(s.sessions, id)
	return true
}

func (s *SessionStore) evictExpiredLocked(now time.Time) {
	if s.TTL <= 0 {
		return
	}
	for id, sess := range s.sessions {
		if now.Sub(sess.LastSeenAt) > s.TTL {
			delete(s.sessions, id)
		}
	}
}

func (s *SessionStore) evictOldestLocked() {
	var oldestID string
	var oldestTime time.Time
	first := true
	for id, sess := range s.sessions {
		if first || sess.LastSeenAt.Before(oldestTime) || (sess.LastSeenAt.Equal(oldestTime) && id < oldestID) {
			oldestID = id
			oldestTime = sess.LastSeenAt
			first = false
		}
	}
	if !first {
		delete(s.sessions, oldestID)
	}
}

func newSessionID() string {
	buf := make([]byte, 12)
	_, _ = rand.Read(buf)
	return "mcp-" + hex.EncodeToString(buf)
}
