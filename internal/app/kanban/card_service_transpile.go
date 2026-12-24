package kbapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// Transpile projects the card identified by id through the named lens, returning
// only the fields that lens exposes. Supported lenses: core, grooming, handoff,
// git. An unrecognised lens yields ErrUnknownLens. When expandRefs is set, each
// dependency in DependsOn is resolved and embedded as a refs array of
// {id, title, status}.
func (s *CardService) Transpile(ctx context.Context, id, lens string, expandRefs bool) (interface{}, error) {
	c, err := s.ports.Reader.GetCard(ctx, id)
	if err != nil {
		return nil, err
	}
	view, err := s.projectLens(ctx, c, lens)
	if err != nil {
		return nil, err
	}
	if expandRefs {
		refs, rerr := s.resolveRefs(ctx, c.DependsOn)
		if rerr != nil {
			return nil, rerr
		}
		view["refs"] = refs
	}
	return view, nil
}

// projectLens builds the field map for the requested lens. handoff is a superset
// of grooming, which is a superset of core; git is an independent projection.
func (s *CardService) projectLens(ctx context.Context, c kanban.Card, lens string) (map[string]interface{}, error) {
	switch lens {
	case "core":
		return coreLens(c), nil
	case "grooming":
		return groomingLens(c), nil
	case "handoff":
		m := groomingLens(c)
		met, total, gerr := s.gateCounts(ctx, c.ID)
		if gerr != nil {
			return nil, gerr
		}
		m["agent"] = c.Agent
		m["git_phase"] = string(c.GitPhase)
		m["branch"] = c.Branch
		m["gates_met"] = met
		m["gates_total"] = total
		return m, nil
	case "git":
		return map[string]interface{}{
			"id":        c.ID,
			"status":    string(c.Status),
			"branch":    c.Branch,
			"git_phase": string(c.GitPhase),
			"agent":     c.Agent,
		}, nil
	default:
		return nil, kanban.ErrUnknownLens
	}
}

func coreLens(c kanban.Card) map[string]interface{} {
	met := 0
	for _, cr := range c.Criteria {
		if cr.Met {
			met++
		}
	}
	return map[string]interface{}{
		"id":             c.ID,
		"status":         string(c.Status),
		"priority":       string(c.Priority),
		"title":          c.Title,
		"criteria_count": len(c.Criteria),
		"met_count":      met,
	}
}

func groomingLens(c kanban.Card) map[string]interface{} {
	m := coreLens(c)
	crit := make([]map[string]interface{}, 0, len(c.Criteria))
	for _, cr := range c.Criteria {
		crit = append(crit, map[string]interface{}{"description": cr.Description, "met": cr.Met})
	}
	m["description"] = c.Description
	m["scope_doc"] = c.ScopeDoc
	m["criteria"] = crit
	return m
}

// gateCounts returns the number of met (non-blocking) gates and the total gate
// count for the card.
func (s *CardService) gateCounts(ctx context.Context, cardID string) (met, total int, err error) {
	gates, err := s.ports.Gates.ListGates(ctx, cardID)
	if err != nil {
		return 0, 0, err
	}
	for _, g := range gates {
		if !g.Blocks() {
			met++
		}
	}
	return met, len(gates), nil
}

// resolveRefs loads each dependency and returns a compact {id,title,status}
// projection used to embed cross-card context in a transpiled view.
func (s *CardService) resolveRefs(ctx context.Context, deps []string) ([]map[string]interface{}, error) {
	refs := make([]map[string]interface{}, 0, len(deps))
	for _, dep := range deps {
		d, err := s.ports.Reader.GetCard(ctx, dep)
		if err != nil {
			return nil, err
		}
		refs = append(refs, map[string]interface{}{"id": d.ID, "title": d.Title, "status": string(d.Status)})
	}
	return refs, nil
}
