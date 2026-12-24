package rbac

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
)

const (
	defaultBotTokenTTL = 30 * time.Minute
	maxBotTokenTTL     = 4 * time.Hour
)

// IssueBotTokenRequest specifies scope parameters for a short-lived remote bot token.
type IssueBotTokenRequest struct {
	WorkspaceID  string
	WorkerID     string
	RunID        string
	CardID       string
	CardTaskID   string
	TTL          time.Duration
	AllowedTools []string
}

// IssuedBotToken pairs the one-time raw bearer secret with its non-secret claims.
type IssuedBotToken struct {
	RawToken string               `json:"token"`
	Claims   rbac.ScopedBotClaims `json:"claims"`
}

type storedBotToken struct {
	hash   string
	claims rbac.ScopedBotClaims
}

// BotTokenService issues, validates, and atomically revokes scoped remote bot tokens.
// Only SHA-256 hashes of raw tokens are stored in memory.
type BotTokenService struct {
	clock  func() time.Time
	mu     sync.RWMutex
	byHash map[string]*storedBotToken
	byID   map[string]*storedBotToken
}

// NewBotTokenService creates a BotTokenService using clock (defaults to time.Now).
func NewBotTokenService(clock func() time.Time) *BotTokenService {
	if clock == nil {
		clock = time.Now
	}
	return &BotTokenService{
		clock:  clock,
		byHash: make(map[string]*storedBotToken),
		byID:   make(map[string]*storedBotToken),
	}
}

// Issue mints a short-lived scoped bearer token for one workspace, worker, and cardtask.
func (s *BotTokenService) Issue(req IssueBotTokenRequest) (IssuedBotToken, error) {
	ws := strings.TrimSpace(req.WorkspaceID)
	worker := strings.TrimSpace(req.WorkerID)
	if ws == "" {
		return IssuedBotToken{}, fmt.Errorf("rbac: workspace_id is required")
	}
	if worker == "" {
		return IssuedBotToken{}, fmt.Errorf("rbac: worker_id is required")
	}
	ttl := req.TTL
	if ttl <= 0 {
		ttl = defaultBotTokenTTL
	}
	if ttl > maxBotTokenTTL {
		ttl = maxBotTokenTTL
	}
	allowed := req.AllowedTools
	if len(allowed) == 0 {
		allowed = rbac.DefaultRemoteBotTools()
	} else {
		allowed = append([]string(nil), allowed...)
	}

	rawSecret, err := randomHex(32)
	if err != nil {
		return IssuedBotToken{}, fmt.Errorf("rbac: generate bot secret: %w", err)
	}
	idHex, err := randomHex(8)
	if err != nil {
		return IssuedBotToken{}, fmt.Errorf("rbac: generate bot token id: %w", err)
	}
	rawToken := "ukar_bot_" + rawSecret
	hash := hashToken(rawToken)
	now := s.clock().UTC()
	claims := rbac.ScopedBotClaims{
		TokenID:      "btk_" + idHex,
		WorkspaceID:  ws,
		WorkerID:     worker,
		RunID:        strings.TrimSpace(req.RunID),
		CardID:       strings.TrimSpace(req.CardID),
		CardTaskID:   strings.TrimSpace(req.CardTaskID),
		AllowedTools: allowed,
		IssuedAt:     now,
		ExpiresAt:    now.Add(ttl),
	}
	rec := &storedBotToken{hash: hash, claims: claims}

	s.mu.Lock()
	s.byHash[hash] = rec
	s.byID[claims.TokenID] = rec
	s.mu.Unlock()

	return IssuedBotToken{RawToken: rawToken, Claims: cloneClaims(claims)}, nil
}

// Authorize validates rawToken and checks fail-closed workspace/cardtask/tool scope.
func (s *BotTokenService) Authorize(rawToken string, req rbac.ScopedAccessRequest) (rbac.ScopedBotClaims, error) {
	trimmed := strings.TrimSpace(rawToken)
	if trimmed == "" {
		return rbac.ScopedBotClaims{}, rbac.ErrMissingBotToken
	}
	hash := hashToken(trimmed)
	s.mu.RLock()
	rec, ok := s.byHash[hash]
	if !ok {
		s.mu.RUnlock()
		return rbac.ScopedBotClaims{}, rbac.ErrInvalidBotToken
	}
	claims := cloneClaims(rec.claims)
	s.mu.RUnlock()

	if err := claims.Authorize(s.clock().UTC(), req); err != nil {
		return rbac.ScopedBotClaims{}, err
	}
	return claims, nil
}

// RevokeToken atomically revokes a token by ID. Returns true if it was active.
func (s *BotTokenService) RevokeToken(tokenID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.byID[strings.TrimSpace(tokenID)]
	if !ok || rec.claims.Revoked {
		return false
	}
	rec.claims.Revoked = true
	rec.claims.RevokedAt = s.clock().UTC()
	return true
}

// RevokeWorker atomically revokes all active tokens belonging to workerID.
func (s *BotTokenService) RevokeWorker(workerID string) int {
	w := strings.TrimSpace(workerID)
	if w == "" {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock().UTC()
	count := 0
	for _, rec := range s.byID {
		if rec.claims.WorkerID == w && !rec.claims.Revoked {
			rec.claims.Revoked = true
			rec.claims.RevokedAt = now
			count++
		}
	}
	return count
}

// RevokeRun atomically revokes all active tokens belonging to runID.
func (s *BotTokenService) RevokeRun(runID string) int {
	r := strings.TrimSpace(runID)
	if r == "" {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock().UTC()
	count := 0
	for _, rec := range s.byID {
		if rec.claims.RunID == r && !rec.claims.Revoked {
			rec.claims.Revoked = true
			rec.claims.RevokedAt = now
			count++
		}
	}
	return count
}

// ActiveTokens returns non-revoked, non-expired tokens for workspaceID (or all if empty).
func (s *BotTokenService) ActiveTokens(workspaceID string) []rbac.ScopedBotClaims {
	now := s.clock().UTC()
	ws := strings.TrimSpace(workspaceID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []rbac.ScopedBotClaims
	for _, rec := range s.byID {
		if rec.claims.Revoked || (!rec.claims.ExpiresAt.IsZero() && !now.Before(rec.claims.ExpiresAt)) {
			continue
		}
		if ws != "" && !strings.EqualFold(rec.claims.WorkspaceID, ws) {
			continue
		}
		out = append(out, cloneClaims(rec.claims))
	}
	return out
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func cloneClaims(c rbac.ScopedBotClaims) rbac.ScopedBotClaims {
	out := c
	out.AllowedTools = append([]string(nil), c.AllowedTools...)
	return out
}
