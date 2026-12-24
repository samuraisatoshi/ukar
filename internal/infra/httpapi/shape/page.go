package shape

import (
	"errors"
	"fmt"
	"strconv"
)

const (
	// DefaultLimit is the row cap of a brief list when the caller sets none.
	DefaultLimit = 25
	// MaxLimit is the highest row cap a caller may ask for.
	MaxLimit = 200
	// TitleChars is the cut of a title in a brief list row.
	TitleChars = 80
)

// ErrBadCursor is the sentinel for a cursor that is not a valid row offset.
var ErrBadCursor = errors.New("invalid cursor")

// Page is one page of a brief list: rows "id|status|title", the total and the next cursor.
type Page struct {
	Total      int      `json:"total"`
	Rows       []string `json:"rows"`
	NextCursor string   `json:"next_cursor,omitempty"`
}

// Row formats one brief list row with the title cut to TitleChars.
func Row(id, status, title string) string {
	return id + "|" + status + "|" + OneLine(title, TitleChars)
}

// Paginate cuts rows to one page. limit<=0 means DefaultLimit; the cursor is
// the opaque offset a previous page returned (empty = first page).
func Paginate(rows []string, limit int, cursor string) (Page, error) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	start := 0
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 0 || n > len(rows) {
			return Page{}, fmt.Errorf("cursor %q for %d rows: %w", CutText(cursor, maxEchoedFormat), len(rows), ErrBadCursor)
		}
		start = n
	}
	end := start + limit
	if end > len(rows) {
		end = len(rows)
	}
	page := Page{Total: len(rows), Rows: append([]string{}, rows[start:end]...)}
	if end < len(rows) {
		page.NextCursor = strconv.Itoa(end)
	}
	return page, nil
}
