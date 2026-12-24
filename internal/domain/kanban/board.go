package kanban

// WIPLimit is the maximum number of cards permitted in a column. A value of
// zero means the column is unlimited.
type WIPLimit int

// Unlimited reports whether the limit imposes no cap.
func (w WIPLimit) Unlimited() bool {
	return w <= 0
}

// Exceeds reports whether placing a card such that the column would hold
// `count` cards would violate the limit. For an unlimited column it is always
// false. `count` is the prospective total (current occupancy + 1).
func (w WIPLimit) Exceeds(count int) bool {
	if w.Unlimited() {
		return false
	}
	return count > int(w)
}

// Column is a single board lane bound to a card status and an optional WIP
// limit.
type Column struct {
	// Status is the card status this column represents.
	Status CardStatus
	// Title is the human-readable column header.
	Title string
	// Limit is the WIP cap (zero = unlimited).
	Limit WIPLimit
}

// Board is the ordered set of columns for a workspace.
type Board struct {
	// Workspace is the workspace identifier the board belongs to.
	Workspace string
	// Columns are the lanes in display order.
	Columns []Column
}

// ColumnFor returns the column matching the given status and whether one was
// found.
func (b Board) ColumnFor(status CardStatus) (Column, bool) {
	for _, c := range b.Columns {
		if c.Status == status {
			return c, true
		}
	}
	return Column{}, false
}
