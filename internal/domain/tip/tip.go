package tip

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ErrContentTooLong is returned when tip content exceeds the 500-character limit.
var ErrContentTooLong = errors.New("tip: content exceeds 500 characters")

// ErrNotFound is returned when an update targets a tip id that does not exist in the
// workspace.
var ErrNotFound = errors.New("tip: not found")

// ErrDuplicateContent is returned when an update would make a tip's content collide
// with another tip in the same workspace (the UNIQUE(workspace_id, content_hash)
// constraint), which would otherwise merge two distinct tips.
var ErrDuplicateContent = errors.New("tip: content already exists in workspace")

// ErrUnknownCategory is returned when a category is not one of the recognised values.
var ErrUnknownCategory = errors.New("tip: unknown category")

// Category classifies a Tip by its intended use.
type Category string

const (
	CategoryFunctional  Category = "functional"
	CategoryDecisional  Category = "decisional"
	CategoryOperational Category = "operational"
)

// validCategory returns true if c is one of the three recognised values.
func validCategory(c Category) bool {
	return c == CategoryFunctional || c == CategoryDecisional || c == CategoryOperational
}

// Tip is the aggregate root for a workspace knowledge hint.
//
// Fields are intentionally plain types to keep (de)serialisation trivial.
// ContentHash is a computed property and is never accepted as constructor input.
type Tip struct {
	ID          string
	WorkspaceID string
	Content     string
	Category    Category
	CreatedAt   time.Time
}

// NewTip constructs a validated Tip aggregate. It generates a UUID for the ID
// and stamps CreatedAt to the current UTC instant.
//
// Returns ErrContentTooLong when content exceeds 500 runes.
func NewTip(workspaceID, content string, category Category) (Tip, error) {
	if len([]rune(content)) > 500 {
		return Tip{}, ErrContentTooLong
	}
	if workspaceID == "" {
		return Tip{}, errors.New("tip: workspaceID must not be empty")
	}
	if !validCategory(category) {
		return Tip{}, fmt.Errorf("%w %q", ErrUnknownCategory, category)
	}
	return Tip{
		ID:          uuid.NewString(),
		WorkspaceID: workspaceID,
		Content:     content,
		Category:    category,
		CreatedAt:   time.Now().UTC(),
	}, nil
}

// Update replaces the mutable fields (content, category) in place, preserving ID and
// CreatedAt, so a tip can be corrected without the delete-and-re-add workaround that
// mints a new id (CD-KB-TIP-CRUD). Validation matches NewTip.
func (t *Tip) Update(content string, category Category) error {
	if len([]rune(content)) > 500 {
		return ErrContentTooLong
	}
	if !validCategory(category) {
		return fmt.Errorf("%w %q", ErrUnknownCategory, category)
	}
	t.Content = content
	t.Category = category
	return nil
}

// ContentHash returns the hex-encoded SHA-256 digest of the tip's content.
// This matches the GENERATED ALWAYS column in workspace_tips and is used as the
// deduplication key within a workspace.
func (t Tip) ContentHash() string {
	sum := sha256.Sum256([]byte(t.Content))
	return fmt.Sprintf("%x", sum)
}
