package context

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// LoopDetectionThreshold flags an approach when identical failures repeat at least twice.
	LoopDetectionThreshold = 2

	// MaxCompactResumeTokens caps the rendered post-compaction resume packet.
	MaxCompactResumeTokens = 400

	// MaxCompactResumeChars mirrors MaxCompactResumeTokens using a 4-byte-per-token estimate.
	MaxCompactResumeChars = MaxCompactResumeTokens * 4

	maxResumeDecisions     = 5
	maxResumeDecisionRunes = 120
	maxResumeDeadEnds      = 5
	maxResumeDeadEndRunes  = 90
)

// FailedAttempt stores one failed execution attempt for anti-loop tracking.
type FailedAttempt struct {
	ID               string    `json:"id"`
	WorkspaceID      string    `json:"workspace_id"`
	SessionID        string    `json:"session_id,omitempty"`
	CardID           string    `json:"card_id,omitempty"`
	TaskID           string    `json:"task_id,omitempty"`
	Approach         string    `json:"approach"`
	ErrorSummary     string    `json:"error_summary"`
	ErrorFingerprint string    `json:"error_fingerprint"`
	PremiseID        string    `json:"premise_id,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

// AttemptRecordResult reports the stored attempt and whether a failure loop is active.
type AttemptRecordResult struct {
	Attempt      FailedAttempt `json:"attempt"`
	RepeatCount  int           `json:"repeat_count"`
	LoopDetected bool          `json:"loop_detected"`
	Warning      string        `json:"warning,omitempty"`
}

// DeadEndEntry summarizes a repeated or recent failed approach inside a resume packet.
type DeadEndEntry struct {
	Fingerprint  string `json:"fingerprint"`
	Approach     string `json:"approach"`
	ErrorSummary string `json:"error_summary"`
	Count        int    `json:"count"`
}

// CompactResumePacket carries bounded post-compaction state for an agent session.
type CompactResumePacket struct {
	WorkspaceID   string         `json:"workspace_id"`
	SessionID     string         `json:"session_id,omitempty"`
	CardID        string         `json:"card_id,omitempty"`
	TaskID        string         `json:"task_id,omitempty"`
	Purpose       string         `json:"purpose,omitempty"`
	LastAction    string         `json:"last_action,omitempty"`
	PlanState     string         `json:"plan_state,omitempty"`
	Decisions       []string       `json:"decisions,omitempty"`
	DomainKnowledge []string       `json:"domain_knowledge,omitempty"`
	DeadEnds        []DeadEndEntry `json:"dead_ends,omitempty"`
	TokenEstimate int            `json:"token_estimate"`
	MaxTokens     int            `json:"max_tokens"`
	Truncated     bool           `json:"truncated"`
	Summary       string         `json:"summary"`
}

// ComputeErrorFingerprint returns a normalized 16-hex SHA-256 prefix for an approach and error pair.
func ComputeErrorFingerprint(approach, errorSummary string) string {
	normApproach := normalizeFingerprintPart(approach)
	normErr := normalizeFingerprintPart(errorSummary)
	sum := sha256.Sum256([]byte(normApproach + "\x00" + normErr))
	return hex.EncodeToString(sum[:8])
}

// NewFailedAttempt validates inputs and creates a FailedAttempt with a deterministic fingerprint.
func NewFailedAttempt(workspaceID, sessionID, cardID, taskID, approach, errorSummary, premiseID string) (FailedAttempt, error) {
	ws := strings.TrimSpace(workspaceID)
	ap := strings.TrimSpace(approach)
	es := strings.TrimSpace(errorSummary)
	if ws == "" {
		return FailedAttempt{}, errors.New("context: failed attempt workspace_id cannot be empty")
	}
	if ap == "" {
		return FailedAttempt{}, errors.New("context: failed attempt approach cannot be empty")
	}
	if es == "" {
		return FailedAttempt{}, errors.New("context: failed attempt error_summary cannot be empty")
	}
	return FailedAttempt{
		ID:               newAttemptID(),
		WorkspaceID:      ws,
		SessionID:        strings.TrimSpace(sessionID),
		CardID:           strings.TrimSpace(cardID),
		TaskID:           strings.TrimSpace(taskID),
		Approach:         ap,
		ErrorSummary:     es,
		ErrorFingerprint: ComputeErrorFingerprint(ap, es),
		PremiseID:        strings.TrimSpace(premiseID),
		CreatedAt:        time.Now().UTC(),
	}, nil
}

// EstimateTokens estimates token count using a conservative 4-byte-per-token ceiling.
func EstimateTokens(text string) int {
	if text == "" {
		return 0
	}
	return (len(text) + 3) / 4
}

// BuildCompactResume assembles a deterministic post-compaction resume packet capped at maxTokens.
func BuildCompactResume(
	workspaceID, cardID, taskID string,
	sess *Session,
	checkpoints []Checkpoint,
	notes []Note,
	attempts []FailedAttempt,
	maxTokens int,
) CompactResumePacket {
	if maxTokens <= 0 || maxTokens > MaxCompactResumeTokens {
		maxTokens = MaxCompactResumeTokens
	}
	ws := strings.TrimSpace(workspaceID)
	cid := strings.TrimSpace(cardID)
	tid := strings.TrimSpace(taskID)

	pkt := CompactResumePacket{
		WorkspaceID: ws,
		CardID:      cid,
		TaskID:      tid,
		MaxTokens:   maxTokens,
	}

	if sess != nil {
		pkt.SessionID = strings.TrimSpace(sess.ID)
		pkt.Purpose = collapseAndTruncate(sess.Purpose, maxResumeDecisionRunes)
	}

	if len(checkpoints) > 0 {
		latest := checkpoints[0]
		for _, cp := range checkpoints[1:] {
			if cp.Sequence > latest.Sequence {
				latest = cp
			}
		}
		pkt.LastAction = collapseAndTruncate(latest.CurrentAction, maxResumeDecisionRunes)
		pkt.PlanState = collapseAndTruncate(latest.PlanState, maxResumeDecisionRunes)
		if pkt.LastAction == "" {
			pkt.LastAction = collapseAndTruncate(latest.Content, maxResumeDecisionRunes)
		}
	}

	pkt.Decisions = selectResumeDecisions(notes)
	pkt.DeadEnds = aggregateDeadEnds(attempts)

	return ApplyCompactResumeBudget(pkt)
}

// ApplyCompactResumeBudget re-renders Summary and enforces MaxTokens by trimming
// DomainKnowledge, then Decisions, before truncating UTF-8 bytes.
func ApplyCompactResumeBudget(pkt CompactResumePacket) CompactResumePacket {
	if pkt.MaxTokens <= 0 || pkt.MaxTokens > MaxCompactResumeTokens {
		pkt.MaxTokens = MaxCompactResumeTokens
	}
	maxChars := pkt.MaxTokens * 4
	summary := renderResumeSummary(pkt)
	for len(summary) > maxChars && len(pkt.DomainKnowledge) > 0 {
		pkt.DomainKnowledge = pkt.DomainKnowledge[:len(pkt.DomainKnowledge)-1]
		pkt.Truncated = true
		summary = renderResumeSummary(pkt)
	}
	for len(summary) > maxChars && len(pkt.Decisions) > 0 {
		pkt.Decisions = pkt.Decisions[:len(pkt.Decisions)-1]
		pkt.Truncated = true
		summary = renderResumeSummary(pkt)
	}
	if len(summary) > maxChars {
		summary = truncateUTF8Bytes(summary, maxChars)
		pkt.Truncated = true
	}
	pkt.Summary = summary
	pkt.TokenEstimate = EstimateTokens(summary)
	return pkt
}

func normalizeFingerprintPart(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

func collapseAndTruncate(s string, maxRunes int) string {
	collapsed := strings.Join(strings.Fields(s), " ")
	if collapsed == "" || maxRunes <= 0 {
		return collapsed
	}
	runes := []rune(collapsed)
	if len(runes) <= maxRunes {
		return collapsed
	}
	if maxRunes <= 3 {
		return string(runes[:maxRunes])
	}
	return string(runes[:maxRunes-3]) + "..."
}

func selectResumeDecisions(notes []Note) []string {
	if len(notes) == 0 {
		return nil
	}
	sorted := make([]Note, len(notes))
	copy(sorted, notes)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].CreatedAt.After(sorted[j].CreatedAt)
	})
	var out []string
	for _, n := range sorted {
		if n.Type != NoteTypeDecision && n.Type != NoteTypeBlocker {
			continue
		}
		text := collapseAndTruncate(n.Content, maxResumeDecisionRunes)
		if text == "" {
			continue
		}
		out = append(out, text)
		if len(out) >= maxResumeDecisions {
			break
		}
	}
	return out
}

func aggregateDeadEnds(attempts []FailedAttempt) []DeadEndEntry {
	if len(attempts) == 0 {
		return nil
	}
	index := make(map[string]int, len(attempts))
	entries := make([]DeadEndEntry, 0, min(len(attempts), maxResumeDeadEnds))
	for _, a := range attempts {
		fp := strings.TrimSpace(a.ErrorFingerprint)
		if fp == "" {
			fp = ComputeErrorFingerprint(a.Approach, a.ErrorSummary)
		}
		if idx, ok := index[fp]; ok {
			entries[idx].Count++
			continue
		}
		index[fp] = len(entries)
		entries = append(entries, DeadEndEntry{
			Fingerprint:  fp,
			Approach:     collapseAndTruncate(a.Approach, maxResumeDeadEndRunes),
			ErrorSummary: collapseAndTruncate(a.ErrorSummary, maxResumeDeadEndRunes),
			Count:        1,
		})
	}
	if len(entries) > maxResumeDeadEnds {
		entries = entries[:maxResumeDeadEnds]
	}
	return entries
}

func renderResumeSummary(pkt CompactResumePacket) string {
	var b strings.Builder
	var header []string
	if pkt.WorkspaceID != "" {
		header = append(header, "WS="+pkt.WorkspaceID)
	}
	if pkt.SessionID != "" {
		header = append(header, "SESSION="+pkt.SessionID)
	}
	if pkt.CardID != "" {
		header = append(header, "CARD="+pkt.CardID)
	}
	if pkt.TaskID != "" {
		header = append(header, "TASK="+pkt.TaskID)
	}
	if len(header) > 0 {
		b.WriteString(strings.Join(header, " "))
	}
	if pkt.Purpose != "" {
		writeLine(&b, "GOAL: "+pkt.Purpose)
	}
	next := pkt.LastAction
	if pkt.PlanState != "" {
		if next != "" {
			next += " | " + pkt.PlanState
		} else {
			next = pkt.PlanState
		}
	}
	if next != "" {
		writeLine(&b, "NEXT: "+next)
	}
	if len(pkt.DeadEnds) > 0 {
		writeLine(&b, "DO_NOT_REPEAT:")
		for _, d := range pkt.DeadEnds {
			writeLine(&b, fmt.Sprintf("- [x%d %s] %s -> %s", d.Count, d.Fingerprint, d.Approach, d.ErrorSummary))
		}
	}
	if len(pkt.DomainKnowledge) > 0 {
		writeLine(&b, "DOMAIN_KNOWLEDGE:")
		for _, item := range pkt.DomainKnowledge {
			writeLine(&b, "- "+item)
		}
	}
	if len(pkt.Decisions) > 0 {
		writeLine(&b, "DECISIONS:")
		for _, dec := range pkt.Decisions {
			writeLine(&b, "- "+dec)
		}
	}
	return b.String()
}

func writeLine(b *strings.Builder, line string) {
	if b.Len() > 0 {
		b.WriteByte('\n')
	}
	b.WriteString(line)
}

func newAttemptID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("fa-%d", time.Now().UTC().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 3 {
		limit := maxBytes
		for limit > 0 && !utf8.RuneStart(s[limit]) {
			limit--
		}
		return s[:limit]
	}
	limit := maxBytes - 3
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit] + "..."
}
