package postgres

import (
	"context"
	"errors"
	"strconv"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var _ icg.PolicyStore = (*PgICGPolicyStore)(nil)

// PgICGPolicyStore implements icg.PolicyStore using pgxpool.
type PgICGPolicyStore struct{ pool *pgxpool.Pool }

func NewPgICGPolicyStore(pool *pgxpool.Pool) *PgICGPolicyStore {
	return &PgICGPolicyStore{pool: pool}
}

func policyNotFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return icg.ErrPolicyNotFound
	}
	return err
}

func policyDuplicate(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (s *PgICGPolicyStore) AddPolicy(ctx context.Context, p icg.Policy) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO icg_policies (id, domain, severity, rule, description, active)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, p.ID, string(p.Domain), string(p.Severity), []byte(p.Rule), p.Description, p.Active)
	if err != nil {
		if policyDuplicate(err) {
			return icg.ErrDuplicatePolicy
		}
		return err
	}
	return nil
}

func (s *PgICGPolicyStore) GetPolicy(ctx context.Context, id string) (icg.Policy, error) {
	var p icg.Policy
	var rule []byte
	var domain, severity string
	err := s.pool.QueryRow(ctx, `
		SELECT id, domain, severity, rule, description, active, created_at
		FROM icg_policies WHERE id = $1
	`, id).Scan(&p.ID, &domain, &severity, &rule, &p.Description, &p.Active, &p.CreatedAt)
	if err != nil {
		return p, policyNotFound(err)
	}
	p.Domain = icg.PolicyDomain(domain)
	p.Severity = icg.PolicySeverity(severity)
	p.Rule = rule
	return p, nil
}

func (s *PgICGPolicyStore) ListPolicies(ctx context.Context, domain icg.PolicyDomain, severity icg.PolicySeverity, activeOnly bool) ([]icg.Policy, error) {
	query := `SELECT id, domain, severity, rule, description, active, created_at FROM icg_policies WHERE 1=1`
	args := []any{}
	n := 1

	if activeOnly {
		query += ` AND active = true`
	}
	if domain != "" {
		query += ` AND domain = $` + strconv.Itoa(n)
		args = append(args, string(domain))
		n++
	}
	if severity != "" {
		query += ` AND severity = $` + strconv.Itoa(n)
		args = append(args, string(severity))
		n++
	}
	query += ` ORDER BY domain, severity, id`

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []icg.Policy
	for rows.Next() {
		var p icg.Policy
		var rule []byte
		var dom, sev string
		if err := rows.Scan(&p.ID, &dom, &sev, &rule, &p.Description, &p.Active, &p.CreatedAt); err != nil {
			return nil, err
		}
		p.Domain = icg.PolicyDomain(dom)
		p.Severity = icg.PolicySeverity(sev)
		p.Rule = rule
		out = append(out, p)
	}
	if out == nil {
		out = []icg.Policy{}
	}
	return out, rows.Err()
}

func (s *PgICGPolicyStore) DeactivatePolicy(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE icg_policies SET active = false WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return icg.ErrPolicyNotFound
	}
	return nil
}

