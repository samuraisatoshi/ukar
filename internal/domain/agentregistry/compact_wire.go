package agentregistry

import (
	"fmt"
	"strings"
)

// CompactWirePrefix identifies the UAP/1 escaped positional TSV format (ADR-017).
const CompactWirePrefix = "UAP/1"

// CompactWireColumns is the fixed column count of a UAP/1 line:
// UAP/1 \t TYPE \t ws \t id \t from \t v \t ref \t ev \t blk \t next
const CompactWireColumns = 10

// CompactMessageType names the bounded set of coordination verbs in UAP/1.
type CompactMessageType string

const (
	CompactACK     CompactMessageType = "ACK"
	CompactReady   CompactMessageType = "READY"
	CompactBlock   CompactMessageType = "BLOCK"
	CompactHandoff CompactMessageType = "HANDOFF"
	CompactVerdict CompactMessageType = "VERDICT"
	CompactStatus  CompactMessageType = "STATUS"
)

// Valid reports whether t is a recognized UAP/1 coordination message type.
func (t CompactMessageType) Valid() bool {
	switch t {
	case CompactACK, CompactReady, CompactBlock, CompactHandoff, CompactVerdict, CompactStatus:
		return true
	default:
		return false
	}
}

// CompactBody contains the sender-supplied coordination fields for UAP/1.
// Identity (WorkspaceID, MessageID, FromAlias) and verification (Verified) are
// always stamped server-side through CompactStamp (ADR-017).
type CompactBody struct {
	Type     CompactMessageType `json:"type"`
	Ref      string             `json:"ref,omitempty"`
	Evidence string             `json:"ev,omitempty"`
	Blocker  string             `json:"blk,omitempty"`
	Next     string             `json:"next,omitempty"`
}

// CompactStamp holds the authoritative metadata stamped by ukar-core.
type CompactStamp struct {
	WorkspaceID string
	MessageID   string
	FromAlias   string
	Verified    bool
}

// CompactMessage combines server-stamped metadata with sender coordination fields.
type CompactMessage struct {
	CompactStamp
	CompactBody
}

// EncodeCompactWire serializes msg into a single UAP/1 escaped positional TSV line.
// Backslash, tab, carriage return, and newline are escaped deterministically.
func EncodeCompactWire(msg CompactMessage) (string, error) {
	if !msg.Type.Valid() {
		return "", fmt.Errorf("agentregistry: invalid compact message type %q", msg.Type)
	}
	if strings.TrimSpace(msg.WorkspaceID) == "" {
		return "", fmt.Errorf("agentregistry: workspace_id is required for UAP/1")
	}
	if strings.TrimSpace(msg.FromAlias) == "" {
		return "", fmt.Errorf("agentregistry: from alias is required for UAP/1")
	}
	verified := "0"
	if msg.Verified {
		verified = "1"
	}
	cols := [CompactWireColumns]string{
		CompactWirePrefix,
		string(msg.Type),
		escapeTSV(msg.WorkspaceID),
		escapeTSV(msg.MessageID),
		escapeTSV(msg.FromAlias),
		verified,
		escapeTSV(msg.Ref),
		escapeTSV(msg.Evidence),
		escapeTSV(msg.Blocker),
		escapeTSV(msg.Next),
	}
	return strings.Join(cols[:], "\t"), nil
}

// DecodeCompactWire parses a single UAP/1 escaped positional TSV line strictly.
// Returns an error on prefix mismatch, wrong column count, invalid type/flag, or
// unknown escape sequence.
func DecodeCompactWire(line string) (CompactMessage, error) {
	if strings.ContainsAny(line, "\r\n") {
		return CompactMessage{}, fmt.Errorf("agentregistry: UAP/1 line must not contain raw newlines")
	}
	parts := strings.Split(line, "\t")
	if len(parts) != CompactWireColumns {
		return CompactMessage{}, fmt.Errorf("agentregistry: UAP/1 expects %d columns, got %d", CompactWireColumns, len(parts))
	}
	if parts[0] != CompactWirePrefix {
		return CompactMessage{}, fmt.Errorf("agentregistry: invalid UAP/1 prefix %q", parts[0])
	}
	msgType := CompactMessageType(parts[1])
	if !msgType.Valid() {
		return CompactMessage{}, fmt.Errorf("agentregistry: invalid compact message type %q", parts[1])
	}
	var verified bool
	switch parts[5] {
	case "0":
		verified = false
	case "1":
		verified = true
	default:
		return CompactMessage{}, fmt.Errorf("agentregistry: invalid UAP/1 verified flag %q", parts[5])
	}
	dec := make([]string, CompactWireColumns)
	for i := 2; i < CompactWireColumns; i++ {
		if i == 5 {
			continue
		}
		v, err := unescapeTSV(parts[i])
		if err != nil {
			return CompactMessage{}, fmt.Errorf("agentregistry: column %d: %w", i, err)
		}
		dec[i] = v
	}
	if strings.TrimSpace(dec[2]) == "" || strings.TrimSpace(dec[4]) == "" {
		return CompactMessage{}, fmt.Errorf("agentregistry: UAP/1 requires non-empty ws and from columns")
	}
	return CompactMessage{
		CompactStamp: CompactStamp{
			WorkspaceID: dec[2],
			MessageID:   dec[3],
			FromAlias:   dec[4],
			Verified:    verified,
		},
		CompactBody: CompactBody{
			Type:     msgType,
			Ref:      dec[6],
			Evidence: dec[7],
			Blocker:  dec[8],
			Next:     dec[9],
		},
	}, nil
}

func escapeTSV(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			b.WriteString(`\\`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func unescapeTSV(s string) (string, error) {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		if i+1 >= len(s) {
			return "", fmt.Errorf("dangling escape at end of field")
		}
		i++
		switch s[i] {
		case '\\':
			b.WriteByte('\\')
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		default:
			return "", fmt.Errorf("unknown escape sequence \\%c", s[i])
		}
	}
	return b.String(), nil
}
