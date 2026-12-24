package rbac

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Sentinel errors for remote cloud bot scoped bearer token RBAC (CD-SWARM-12).
var (
	ErrMissingBotToken         = errors.New("rbac: missing bearer token")
	ErrInvalidBotToken         = errors.New("rbac: invalid bot token")
	ErrExpiredBotToken         = errors.New("rbac: bot token expired")
	ErrRevokedBotToken         = errors.New("rbac: bot token revoked")
	ErrCrossWorkspaceForbidden = errors.New("rbac: cross-workspace access forbidden")
	ErrCrossTaskForbidden      = errors.New("rbac: cross-cardtask access forbidden")
	ErrToolNotAllowed          = errors.New("rbac: tool not allowed for remote bot")
)

// ScopedBotClaims binds one remote bot token strictly to a workspace, worker, and cardtask.
type ScopedBotClaims struct {
	TokenID      string    `json:"token_id"`
	WorkspaceID  string    `json:"workspace_id"`
	WorkerID     string    `json:"worker_id"`
	RunID        string    `json:"run_id,omitempty"`
	CardID       string    `json:"card_id,omitempty"`
	CardTaskID   string    `json:"card_task_id,omitempty"`
	AllowedTools []string  `json:"allowed_tools"`
	IssuedAt     time.Time `json:"issued_at"`
	ExpiresAt    time.Time `json:"expires_at"`
	Revoked      bool      `json:"revoked"`
	RevokedAt    time.Time `json:"revoked_at,omitempty"`
}

// ScopedAccessRequest describes one incoming remote MCP request to authorize.
type ScopedAccessRequest struct {
	WorkspaceID string
	CardTaskID  string
	ToolName    string
}

// DefaultRemoteBotTools returns the curated safe tool allowlist for remote cloud bots.
func DefaultRemoteBotTools() []string {
	return []string{
		"kanban.next-step",
		"kanban.card-get",
		"cardtask.get",
		"cardtask.list",
		"cardtask.move",
		"cardtask.update",
		"cardtask.validate",
		"domainmap.rag-search",
		"file.read",
		"file.read-section",
		"file.search",
		"file.create",
		"file.edit-lines",
		"ontology.query",
		"workspace.kb-search",
	}
}

// IsAuthError reports whether err indicates an unauthenticated token failure (HTTP 401).
func IsAuthError(err error) bool {
	return errors.Is(err, ErrMissingBotToken) ||
		errors.Is(err, ErrInvalidBotToken) ||
		errors.Is(err, ErrExpiredBotToken) ||
		errors.Is(err, ErrRevokedBotToken)
}

// IsForbiddenError reports whether err indicates an authorization scope failure (HTTP 403).
func IsForbiddenError(err error) bool {
	return errors.Is(err, ErrCrossWorkspaceForbidden) ||
		errors.Is(err, ErrCrossTaskForbidden) ||
		errors.Is(err, ErrToolNotAllowed)
}

// Authorize evaluates fail-closed RBAC for a scoped remote bot token.
func (c ScopedBotClaims) Authorize(now time.Time, req ScopedAccessRequest) error {
	if c.Revoked {
		return ErrRevokedBotToken
	}
	if !c.ExpiresAt.IsZero() && !now.Before(c.ExpiresAt) {
		return ErrExpiredBotToken
	}
	reqWS := strings.TrimSpace(req.WorkspaceID)
	if reqWS == "" {
		return fmt.Errorf("%w: missing target workspace", ErrCrossWorkspaceForbidden)
	}
	if !strings.EqualFold(reqWS, strings.TrimSpace(c.WorkspaceID)) {
		return fmt.Errorf("%w: token=%q request=%q", ErrCrossWorkspaceForbidden, c.WorkspaceID, reqWS)
	}

	tool := normalizeToolName(req.ToolName)
	reqTask := strings.TrimSpace(req.CardTaskID)
	boundTask := strings.TrimSpace(c.CardTaskID)

	if boundTask != "" {
		if reqTask != "" && reqTask != boundTask {
			return fmt.Errorf("%w: token=%q request=%q", ErrCrossTaskForbidden, boundTask, reqTask)
		}
		if isMutatingCardTaskTool(tool) && reqTask != boundTask {
			return fmt.Errorf("%w: tool %q requires cardtask %q", ErrCrossTaskForbidden, tool, boundTask)
		}
	}

	if tool != "" && !toolAllowed(tool, c.AllowedTools) {
		return fmt.Errorf("%w: %q", ErrToolNotAllowed, tool)
	}
	return nil
}

func normalizeToolName(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func isMutatingCardTaskTool(tool string) bool {
	switch tool {
	case "cardtask.move", "cardtask.update", "cardtask.validate", "cardtask.integrate":
		return true
	}
	return false
}

func toolAllowed(tool string, allow []string) bool {
	for _, a := range allow {
		if normalizeToolName(a) == tool {
			return true
		}
	}
	return false
}
