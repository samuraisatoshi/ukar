package secsurfaceapp

// edge_auth_input.go — load, verify and apply the edge auth file of the policy commit (CD-SECSURF-EDGE-AUTH).
// Spec: obsidian-vault/12-Scope-Docs/CD-SECSURF-EDGE-AUTH.md. An unverified wrapper closes nothing.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

// EdgeAuthParser parses the bytes of an edge auth file strictly.
type EdgeAuthParser func([]byte) (secsurface.EdgeAuth, error)

// edgeAuthInput is the edge auth file of the policy commit. Present false means the repo declares none.
type edgeAuthInput struct {
	Present bool
	Auth    secsurface.EdgeAuth
	Digest  string
	Commit  string
	Err     error
}

// loadEdgeAuth reads the edge auth file from a listing of the policy commit. A bad file is an error, never no file.
func loadEdgeAuth(ctx context.Context, tree TreeReader, listing secsurface.TreeListing, commit string, parse EdgeAuthParser) edgeAuthInput {
	in := edgeAuthInput{Commit: commit}
	for _, f := range listing.Files {
		if f.Path != secsurface.EdgeAuthPath {
			continue
		}
		in.Present = true
		if parse == nil {
			in.Err = fmt.Errorf("%s at %s: the edge auth parser is required", f.Path, commit)
			return in
		}
		if f.Size > secsurface.MaxMarkerRead {
			in.Err = fmt.Errorf("%s at %s is over the read cap of %d bytes", f.Path, commit, secsurface.MaxMarkerRead)
			return in
		}
		raw, err := tree.ReadFile(ctx, f)
		if err != nil {
			in.Err = fmt.Errorf("edge auth at %s: %w", commit, err)
			return in
		}
		if in.Auth, err = parse(raw); err != nil {
			in.Err = fmt.Errorf("edge auth at %s: %w", commit, err)
			return in
		}
		sum := sha256.Sum256(raw)
		in.Digest = hex.EncodeToString(sum[:])
	}
	return in
}

// edgeGuard is one wrapper with its verification result and the handlers it closes.
type edgeGuard struct {
	w        secsurface.EdgeWrapper
	verified bool
	why      string
	closed   int
	paths    []string
}

// verifyEdge checks that each wrapper and its applied_in are entities, and that applied_in calls the wrapper.
func verifyEdge(in edgeAuthInput, entities map[string]string, calls []domainmap.Relation) []*edgeGuard {
	edges := map[string]bool{}
	for _, c := range calls {
		edges[c.From+"\x00"+c.To] = true
	}
	var out []*edgeGuard
	for _, w := range in.Auth.Wrappers {
		g := &edgeGuard{w: w}
		switch {
		case entities[w.FQN] == "":
			g.why = fmt.Sprintf("not_evaluated: wrapper %s is not in the domain map", w.FQN)
		case entities[w.AppliedIn] == "":
			g.why = fmt.Sprintf("not_evaluated: applied_in %s is not in the domain map", w.AppliedIn)
		case !edges[w.AppliedIn+"\x00"+w.FQN]:
			g.why = fmt.Sprintf("not_evaluated: the call graph has no call %s -> %s", w.AppliedIn, w.FQN)
		default:
			g.verified = true
		}
		out = append(out, g)
	}
	return out
}

// guardOf gives the first verified wrapper in front of a handler, or nil.
func guardOf(guards []*edgeGuard, handler string) *edgeGuard {
	for _, g := range guards {
		if g.verified && g.w.Guards(handler) {
			return g
		}
	}
	return nil
}

// wrapperFQNs gives the entity names that the verification needs.
func wrapperFQNs(in edgeAuthInput) []string {
	var out []string
	for _, w := range in.Auth.Wrappers {
		out = append(out, w.FQN, w.AppliedIn)
	}
	return out
}

// edgeOutcomes gives one outcome for each wrapper: pass with the closed paths, or needs_evidence with the cause.
func edgeOutcomes(in edgeAuthInput, guards []*edgeGuard) ([]secsurface.Outcome, []string) {
	lines := []string{fmt.Sprintf("edgeauth|%v|%s", in.Present, in.Digest)}
	var out []secsurface.Outcome
	for _, g := range guards {
		lines = append(lines, fmt.Sprintf("edgeverify|%s|%s|%v", g.w.FQN, g.w.AppliedIn, g.verified))
		subject := "edge-auth:" + g.w.FQN
		if !g.verified {
			out = append(out, secsurface.Outcome{Subject: subject, Verdict: secsurface.VerdictNeedsEvidence, Evidence: []string{g.why}})
			continue
		}
		ev := []string{fmt.Sprintf("closed: edge auth %s applied in %s (%s at %s)", g.w.FQN, g.w.AppliedIn, secsurface.EdgeAuthPath, in.Commit),
			fmt.Sprintf("covered handlers: %d", g.closed)}
		out = append(out, secsurface.Outcome{Subject: subject, Verdict: secsurface.VerdictPass, Evidence: capped(append(ev, g.paths...))})
	}
	return out, lines
}
