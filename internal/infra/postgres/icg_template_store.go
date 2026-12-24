package postgres

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/jackc/pgx/v5"
)

// UpsertTemplate inserts or replaces a Go template body for an entity_type.
func (s *PgICGStore) UpsertTemplate(ctx context.Context, t icg.Template) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO icg_templates (entity_type, template_body, description, updated_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (entity_type) DO UPDATE SET
			template_body = EXCLUDED.template_body,
			description   = EXCLUDED.description,
			updated_at    = now()
	`, t.EntityType, t.TemplateBody, t.Description)
	return err
}

// GetTemplate returns the registered template for entityType, or ErrTemplateNotFound.
func (s *PgICGStore) GetTemplate(ctx context.Context, entityType string) (icg.Template, error) {
	var t icg.Template
	err := s.pool.QueryRow(ctx, `
		SELECT entity_type, template_body, description, updated_at
		FROM icg_templates WHERE entity_type = $1
	`, entityType).Scan(&t.EntityType, &t.TemplateBody, &t.Description, &t.UpdatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return t, icg.ErrTemplateNotFound
		}
		return t, err
	}
	return t, nil
}

// ListTemplates returns all registered templates ordered by entity_type.
func (s *PgICGStore) ListTemplates(ctx context.Context) ([]icg.Template, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT entity_type, template_body, description, updated_at
		FROM icg_templates ORDER BY entity_type
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []icg.Template
	for rows.Next() {
		var t icg.Template
		if err := rows.Scan(&t.EntityType, &t.TemplateBody, &t.Description, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
