package context

import (
	"sort"
	"strings"
	"time"
)

// DecisionTrailHeader is the canonical TSV column header for decision trails.
const DecisionTrailHeader = "ts\tphase\tdecision\twhy\tevidence\tresult"

// DecisionRow represents one chronological row in a session decision trail.
type DecisionRow struct {
	TS       time.Time
	Phase    string
	Decision string
	Why      string
	Evidence string
	Result   string
	SortKey  string
}

// DecisionTrail holds the projected TSV decision trail for one context session.
type DecisionTrail struct {
	SessionID   string `json:"session_id"`
	WorkspaceID string `json:"workspace_id"`
	RowCount    int    `json:"row_count"`
	TSV         string `json:"tsv"`
}

// SanitizeTSVCell keeps one TSV cell single-line and neutralizes spreadsheet formulas.
func SanitizeTSVCell(raw string) string {
	s := strings.ReplaceAll(raw, "\t", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	if s != "" {
		switch s[0] {
		case '=', '+', '-', '@':
			s = "'" + s
		}
	}
	return s
}

// BuildDecisionTrail projects a session, its notes, and its checkpoints into TSV.
func BuildDecisionTrail(sess Session, notes []Note, checkpoints []Checkpoint) DecisionTrail {
	rows := make([]DecisionRow, 0, 2+len(notes)+len(checkpoints))
	rows = append(rows, DecisionRow{
		TS:       sess.StartedAt.UTC(),
		Phase:    "start",
		Decision: sess.Purpose,
		Why:      string(sess.SessionType),
		Evidence: sess.ID,
		Result:   string(sess.State),
		SortKey:  "0-start",
	})
	for _, n := range notes {
		if n.SessionID != sess.ID {
			continue
		}
		rows = append(rows, DecisionRow{
			TS:       n.CreatedAt.UTC(),
			Phase:    string(n.Type),
			Decision: n.Content,
			Why:      strings.Join(n.Tags, ","),
			Evidence: n.ID,
			Result:   "recorded",
			SortKey:  "1-note-" + n.ID,
		})
	}
	for _, cp := range checkpoints {
		if cp.SessionID != sess.ID {
			continue
		}
		rows = append(rows, DecisionRow{
			TS:       cp.CreatedAt.UTC(),
			Phase:    "checkpoint",
			Decision: cp.Content,
			Why:      cp.CurrentAction,
			Evidence: cp.ID,
			Result:   cp.PlanState,
			SortKey:  "2-cp-" + cp.ID,
		})
	}
	if sess.FinishedAt != nil && !sess.FinishedAt.IsZero() {
		rows = append(rows, DecisionRow{
			TS:       sess.FinishedAt.UTC(),
			Phase:    "finish",
			Decision: sess.Summary,
			Why:      "session-complete",
			Evidence: sess.ID,
			Result:   string(sess.State),
			SortKey:  "3-finish",
		})
	}

	sort.SliceStable(rows, func(i, j int) bool {
		if !rows[i].TS.Equal(rows[j].TS) {
			return rows[i].TS.Before(rows[j].TS)
		}
		return rows[i].SortKey < rows[j].SortKey
	})

	var b strings.Builder
	b.WriteString(DecisionTrailHeader)
	b.WriteByte('\n')
	for _, r := range rows {
		b.WriteString(SanitizeTSVCell(r.TS.Format(time.RFC3339)))
		b.WriteByte('\t')
		b.WriteString(SanitizeTSVCell(r.Phase))
		b.WriteByte('\t')
		b.WriteString(SanitizeTSVCell(r.Decision))
		b.WriteByte('\t')
		b.WriteString(SanitizeTSVCell(r.Why))
		b.WriteByte('\t')
		b.WriteString(SanitizeTSVCell(r.Evidence))
		b.WriteByte('\t')
		b.WriteString(SanitizeTSVCell(r.Result))
		b.WriteByte('\n')
	}

	return DecisionTrail{
		SessionID:   sess.ID,
		WorkspaceID: sess.WorkspaceID,
		RowCount:    len(rows),
		TSV:         b.String(),
	}
}
