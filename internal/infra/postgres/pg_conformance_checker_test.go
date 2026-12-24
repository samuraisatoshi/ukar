package postgres

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestRuleErrorText_GivesRuleAndSQLStateButNoDriverText(t *testing.T) {
	pgErr := &pgconn.PgError{Code: "22P02", Message: `invalid input syntax for type boolean: "secret-value"`}
	got := ruleErrorText("unregistered-cloud-object", fmt.Errorf("R4 env-var rows: %w", pgErr))
	for _, want := range []string{"unregistered-cloud-object", "SQLSTATE 22P02", "ukar-core log"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in %q", want, got)
		}
	}
	if strings.Contains(got, "secret-value") {
		t.Errorf("the caller text must not hold the driver message: %q", got)
	}
}

func TestRuleErrorText_NonDatabaseError(t *testing.T) {
	got := ruleErrorText("orphan-entity", errors.New("boom with row data"))
	if !strings.Contains(got, "orphan-entity") || strings.Contains(got, "row data") {
		t.Errorf("unexpected text: %q", got)
	}
}

func TestRuleNames_MatchTheRegistryOrder(t *testing.T) {
	c := NewConformanceChecker(nil)
	want := []string{"contract-has-implementor", "ddd-layering", "orphan-entity", "unregistered-cloud-object", "config-without-context"}
	got := c.RuleNames()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("want %v, got %v", want, got)
	}
}
