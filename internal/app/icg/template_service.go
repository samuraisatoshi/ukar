package icgapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"text/template"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// RegisterTemplate validates and persists a Go template for an entity_type.
func (s *Service) RegisterTemplate(ctx context.Context, entityType, body, description string) (icg.Template, error) {
	if entityType == "" || body == "" {
		return icg.Template{}, fmt.Errorf("icg: entity_type and template_body are required")
	}
	if _, err := template.New("").Parse(body); err != nil {
		return icg.Template{}, fmt.Errorf("icg: invalid template syntax: %w", err)
	}
	t := icg.Template{EntityType: entityType, TemplateBody: body, Description: description}
	if err := s.store.UpsertTemplate(ctx, t); err != nil {
		return icg.Template{}, err
	}
	return s.store.GetTemplate(ctx, entityType)
}

// RenderTemplate renders the stored template for all entities of entityType in env.
func (s *Service) RenderTemplate(ctx context.Context, workspaceID, entityType, env string) (string, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return "", err
	}
	tmpl, err := s.store.GetTemplate(ctx, entityType)
	if err != nil {
		return "", err
	}
	t, err := template.New(entityType).Parse(tmpl.TemplateBody)
	if err != nil {
		return "", fmt.Errorf("icg: template parse error: %w", err)
	}
	entities, err := s.store.ListEntities(ctx, workspaceID, env, entityType, "")
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, e := range entities {
		data := buildEntityData(e, env)
		var buf bytes.Buffer
		if err := t.Execute(&buf, data); err != nil {
			return "", fmt.Errorf("icg: render error for entity %s: %w", e.ID, err)
		}
		sb.WriteString(buf.String())
		sb.WriteString("\n")
	}
	return sb.String(), nil
}

// ListTemplates returns all registered templates.
func (s *Service) ListTemplates(ctx context.Context) ([]icg.Template, error) {
	return s.store.ListTemplates(ctx)
}

// entityTemplateData is the data exposed to Go templates for each entity.
type entityTemplateData struct {
	ID       string
	TypeID   string
	Env      string
	Name     string
	ParentID string
	Meta     map[string]interface{}
}

// buildEntityData constructs the template data for an entity.
func buildEntityData(e icg.Entity, env string) entityTemplateData {
	data := entityTemplateData{
		ID:       e.ID,
		TypeID:   e.TypeID,
		Env:      coalesce(e.Env, env),
		Name:     e.Name,
		ParentID: e.ParentID,
		Meta:     map[string]interface{}{},
	}
	if len(e.Metadata) > 0 {
		_ = json.Unmarshal(e.Metadata, &data.Meta)
	}
	return data
}
