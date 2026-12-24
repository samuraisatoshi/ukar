// mapDuplicate unit tests (CD-CARDTASK-DECOMPOSE-500): 23505 → ErrDuplicate,
// everything else passes through untouched.
package cardtask

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
)

func TestMapDuplicate_UniqueViolation(t *testing.T) {
	err := mapDuplicate(&pgconn.PgError{Code: "23505", Message: "duplicate key value violates unique constraint"})
	if !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("23505 must map to ErrDuplicate, got: %v", err)
	}
	// Wrapped (as insertTask does) must still match for the HTTP layer.
	wrapped := fmt.Errorf("cardtask.pg: insert task: %w", err)
	if !errors.Is(wrapped, domain.ErrDuplicate) {
		t.Fatalf("wrapped 23505 must still match ErrDuplicate, got: %v", wrapped)
	}
}

func TestMapDuplicate_OtherErrorsPassThrough(t *testing.T) {
	fk := &pgconn.PgError{Code: "23503", Message: "foreign key violation"}
	if got := mapDuplicate(fk); !errors.Is(got, fk) {
		t.Fatalf("non-23505 pg error must pass through, got: %v", got)
	}
	plain := errors.New("boom")
	if got := mapDuplicate(plain); got != plain {
		t.Fatalf("plain error must pass through, got: %v", got)
	}
}
