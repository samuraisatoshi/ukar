package secsurfaceapp

// detect_attack_infra.go — attack paths in the ICG graph: public workload to datastore (CD-SECSURF-ATTACK-PATHS).
// Exposure is the stored ingress key and auth is the manifest auth_mode. Unknown is needs_evidence; there is no live read.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

// EdgeLister gives the ICG edges of a workspace, in every env.
type EdgeLister interface {
	Edges(ctx context.Context, workspaceID string) ([]icg.Edge, error)
}

// AuthModeReader gives the declared auth_mode of each manifest, keyed by the id of its ICG entity.
type AuthModeReader interface {
	AuthModes(ctx context.Context, workspaceID string) (map[string]deploy.AuthMode, error)
}

type infraPathDetector struct {
	entities EntityLister
	edges    EdgeLister
	auth     AuthModeReader
	tbox     icg.TBox
}

// infraExposure reads the stored ingress key. Only the exact Cloud Run values are known.
func infraExposure(meta json.RawMessage) (deploy.Exposure, error) {
	if len(meta) == 0 {
		return deploy.ExposureUnknown, nil
	}
	var m map[string]any
	if err := json.Unmarshal(meta, &m); err != nil {
		return deploy.ExposureUnknown, fmt.Errorf("metadata is not a JSON object: %w", err)
	}
	switch m["ingress"] {
	case "all":
		return deploy.ExposureInternet, nil
	case "internal":
		return deploy.ExposureInternal, nil
	}
	return deploy.ExposureUnknown, nil
}

func (d *infraPathDetector) Detect(ctx context.Context, t secsurface.Target, c secsurface.Check) secsurface.DetectorResult {
	fail := func(err error) secsurface.DetectorResult {
		return secsurface.DetectorResult{Err: fmt.Errorf("attack_path %s (infra): %w", c.ID, err)}
	}
	_, maxDepth, err := secsurface.AttackPathParams(c.Detector.Params)
	if err != nil {
		return fail(err)
	}
	if d.entities == nil || d.edges == nil || d.auth == nil {
		return fail(fmt.Errorf("the ICG entity, edge and auth readers are required"))
	}
	ents, err := d.entities.Entities(ctx, t.Workspace)
	if err != nil {
		return fail(err)
	}
	edges, err := d.edges.Edges(ctx, t.Workspace)
	if err != nil {
		return fail(err)
	}
	auths, err := d.auth.AuthModes(ctx, t.Workspace)
	if err != nil {
		return fail(err)
	}
	g, byID, lines := d.graph(ents, edges)
	searches, err := secsurface.FindAttackPaths(g, maxDepth)
	if err != nil {
		return fail(err)
	}
	label := func(id string) string {
		if e, ok := byID[id]; ok {
			return e.Env + "/" + e.TypeID + "/" + e.Name
		}
		return id
	}
	var out []secsurface.Outcome
	for _, s := range searches {
		if len(s.Paths) == 0 && !s.Truncated {
			continue
		}
		e := byID[s.Entry]
		exp, err := infraExposure(e.Metadata)
		if err != nil {
			return fail(fmt.Errorf("entity %s: %w", e.ID, err))
		}
		auth := auths[e.ID]
		lines = append(lines, fmt.Sprintf("auth|%s|%s", e.ID, auth))
		out = append(out, infraOutcome(label(e.ID), exp, auth, pathEvidence(c, s, label), len(s.Paths) > 0))
	}
	switch {
	case len(ents) == 0:
		out = noDataOutcome("not_evaluated: the workspace has no ICG entity")
	case len(out) == 0:
		out = noEntryOutcome("no workload or endpoint reaches a datastore in the ICG graph")
	}
	return secsurface.DetectorResult{Outcomes: out, Digest: digestOf(lines)}
}

// infraOutcome closes a path on internal ingress or a declared auth mode, and fails only a known public, unauthenticated entry.
func infraOutcome(subject string, exp deploy.Exposure, auth deploy.AuthMode, ev []string, open bool) secsurface.Outcome {
	o := secsurface.Outcome{Subject: subject, Evidence: ev}
	switch {
	case exp == deploy.ExposureInternal:
		o.Verdict, o.Evidence = secsurface.VerdictPass, append(ev, "closed: ingress internal")
	case auth == deploy.AuthModeIAM || auth == deploy.AuthModeApp:
		o.Verdict, o.Evidence = secsurface.VerdictPass, append(ev, "closed: auth_mode "+string(auth))
	case !open:
		o.Verdict = secsurface.VerdictNeedsEvidence
	case exp == deploy.ExposureInternet && auth == deploy.AuthModePublic:
		o.Verdict, o.Evidence = secsurface.VerdictFail, append(ev, "open: ingress all and auth_mode public")
	default:
		o.Verdict = secsurface.VerdictNeedsEvidence
		o.Evidence = append(ev, fmt.Sprintf("unknown: ingress %q, auth_mode %q", string(exp), string(auth)))
	}
	return o
}

// graph builds the ICG path graph. An edge between two envs, or to an entity the workspace does not hold, is not followed.
func (d *infraPathDetector) graph(ents []icg.Entity, edges []icg.Edge) (secsurface.PathGraph, map[string]icg.Entity, []string) {
	g := secsurface.PathGraph{Nodes: map[string]secsurface.PathNode{}, Edges: map[string][]string{}}
	byID := make(map[string]icg.Entity, len(ents))
	var lines []string
	for _, e := range ents {
		byID[e.ID] = e
		g.Nodes[e.ID] = secsurface.PathNode{
			Entry: d.tbox.IsA(e.TypeID, "compute_workload") || d.tbox.IsA(e.TypeID, "endpoint"),
			Sink:  d.tbox.IsA(e.TypeID, "datastore"),
		}
		lines = append(lines, fmt.Sprintf("node|%s|%s|%s", e.ID, e.TypeID, e.Metadata))
	}
	for _, ed := range edges {
		from, okF := byID[ed.FromID]
		to, okT := byID[ed.ToID]
		if !okF || !okT || from.Env != to.Env {
			continue
		}
		g.Edges[ed.FromID] = append(g.Edges[ed.FromID], ed.ToID)
		lines = append(lines, fmt.Sprintf("edge|%s|%s|%s", ed.FromID, ed.RelationType, ed.ToID))
	}
	sort.Strings(lines)
	return g, byID, lines
}
