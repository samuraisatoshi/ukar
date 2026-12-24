package agentregistry

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	MsgTypeData   = "data"
	MsgTypeStatus = "status"
	MsgTypeError  = "error"

	ScopeIntra = "intra"
	ScopeCross = "cross"
)

var (
	ErrInvalidMessageType = errors.New("agentregistry: message_type must be data|status|error")
	ErrInvalidScope       = errors.New("agentregistry: scope must be intra|cross")
)

// MessageEnvelope carries a structured A2A message between agent sessions.
type MessageEnvelope struct {
	SenderSession   string    `json:"sender_session"`
	SenderAlias     string    `json:"sender_alias,omitempty"`
	SenderWorkspace string    `json:"sender_workspace"`
	MessageType     string    `json:"message_type"`
	Scope           string    `json:"scope"`
	CorrelationID   string    `json:"correlation_id,omitempty"`
	BoardContext    *BoardCtx `json:"board_context,omitempty"`
	Artifacts       []string  `json:"artifacts,omitempty"`
	Payload         string    `json:"payload"`
	SentAt          time.Time `json:"sent_at"`
	Signature       string    `json:"signature,omitempty"` // HMAC-SHA256 do digest canônico (CD-982), hex-encoded
	Verified        bool      `json:"verified,omitempty"`  // set by broker — não incluir no cálculo do HMAC
}

// SigningCanonical returns the canonical string for HMAC signing (CD-982/984).
// Format: sender_session|sender_workspace|scope|message_type|payload|correlation_id|artifacts|board_card_id
// artifacts is sorted for deterministic serialization; board_card_id is empty when BoardContext is nil.
func (e *MessageEnvelope) SigningCanonical() string {
	arts := make([]string, len(e.Artifacts))
	copy(arts, e.Artifacts)
	sort.Strings(arts)

	boardCardID := ""
	if e.BoardContext != nil {
		boardCardID = e.BoardContext.CardID
	}

	return strings.Join([]string{
		e.SenderSession, e.SenderWorkspace, e.Scope,
		e.MessageType, e.Payload, e.CorrelationID,
		strings.Join(arts, ","), boardCardID,
	}, "|")
}


// BoardCtx links an envelope to a kanban card.
type BoardCtx struct {
	CardID string `json:"card_id,omitempty"`
}

// Validate checks message_type, scope, and artifact qualification rules.
func (e *MessageEnvelope) Validate() error {
	switch e.MessageType {
	case MsgTypeData, MsgTypeStatus, MsgTypeError:
	default:
		return ErrInvalidMessageType
	}
	switch e.Scope {
	case ScopeIntra, ScopeCross:
	default:
		return ErrInvalidScope
	}
	for _, a := range e.Artifacts {
		if e.Scope == ScopeCross && !isQualifiedVaultRef(a) {
			return fmt.Errorf("agentregistry: cross-workspace artifact must be vault://{workspace}/{path}: %s", a)
		}
	}
	return nil
}

// isQualifiedVaultRef returns true when ref is not a vault:// URI, or when it
// follows vault://{workspace_id}/{path} with a non-empty workspace and a path
// that contains at least one slash (e.g. vault://ws-1/KB/file.md).
func isQualifiedVaultRef(ref string) bool {
	if !strings.HasPrefix(ref, "vault://") {
		return true
	}
	rest := strings.TrimPrefix(ref, "vault://")
	idx := strings.Index(rest, "/")
	if idx <= 0 {
		return false
	}
	path := rest[idx+1:]
	return strings.Contains(path, "/")
}
