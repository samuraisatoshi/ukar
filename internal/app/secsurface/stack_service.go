package secsurfaceapp

// stack_service.go — resolve the active packs of one workspace commit (CD-SECSURF-STACK-RESOLVER).

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// TreeReader reads one commit of the workspace repository. It never reads the working directory.
type TreeReader interface {
	ResolveCommit(ctx context.Context, rev string) (string, error)
	ListFiles(ctx context.Context, commit string) (secsurface.TreeListing, error)
	ReadFile(ctx context.Context, f secsurface.TreeFile) ([]byte, error)
}

// StackReader gives the declared stack of a workspace (the workspace service).
type StackReader interface {
	ReadStack(ctx context.Context, workspaceID string) (workspace.StackReading, error)
}

// TypeLister gives the ICG type ids of the deploy manifests and of the ICG entities of a workspace.
type TypeLister interface {
	ManifestTypes(ctx context.Context, workspaceID string) ([]string, error)
	EntityTypes(ctx context.Context, workspaceID string) ([]string, error)
}

// StackResolver joins the sources and calls the pure resolver.
type StackResolver struct {
	stack StackReader
	types TypeLister
	packs secsurface.PackSet
	vocab secsurface.StackVocab
}

// NewStackResolver refuses a resolver with no packs, so that no pack is never read as no check.
func NewStackResolver(stack StackReader, types TypeLister, packs secsurface.PackSet, vocab secsurface.StackVocab) (*StackResolver, error) {
	if stack == nil || types == nil {
		return nil, fmt.Errorf("stack resolver: a port is nil")
	}
	if len(packs.Packs) == 0 {
		return nil, fmt.Errorf("%w: stack resolver: no packs are loaded", secsurface.ErrPackInvalid)
	}
	if err := secsurface.ValidateActivation(packs.Packs, vocab); err != nil {
		return nil, err
	}
	return &StackResolver{stack: stack, types: types, packs: packs, vocab: vocab}, nil
}

// Resolve gives the active packs of the workspace at rev, read from tree.
func (r *StackResolver) Resolve(ctx context.Context, workspaceID string, tree TreeReader, rev string) (secsurface.Resolution, error) {
	commit, err := tree.ResolveCommit(ctx, rev)
	if err != nil {
		return secsurface.Resolution{}, fmt.Errorf("stack resolver: workspace %s: %w", workspaceID, err)
	}
	reading, err := r.stack.ReadStack(ctx, workspaceID)
	if err != nil {
		return secsurface.Resolution{}, fmt.Errorf("stack resolver: workspace %s: %w", workspaceID, err)
	}
	manifests, err := r.types.ManifestTypes(ctx, workspaceID)
	if err != nil {
		return secsurface.Resolution{}, fmt.Errorf("stack resolver: workspace %s: manifest types: %w", workspaceID, err)
	}
	entities, err := r.types.EntityTypes(ctx, workspaceID)
	if err != nil {
		return secsurface.Resolution{}, fmt.Errorf("stack resolver: workspace %s: entity types: %w", workspaceID, err)
	}
	listing, err := tree.ListFiles(ctx, commit)
	if err != nil {
		return secsurface.Resolution{}, fmt.Errorf("stack resolver: workspace %s: %w", workspaceID, err)
	}
	scan, err := secsurface.ScanMarkers(r.vocab.Markers, listing.Files, func(f secsurface.TreeFile) ([]byte, error) { return tree.ReadFile(ctx, f) })
	if err != nil {
		return secsurface.Resolution{}, fmt.Errorf("stack resolver: workspace %s: %w", workspaceID, err)
	}
	scan.Skipped += listing.Skipped
	in := secsurface.StackInputs{
		Commit: commit, Techs: reading.Techs, Platforms: reading.Platforms, PlatformSource: reading.PlatformSource,
		ManifestTypes: manifests, ICGTypes: entities, Markers: scan, Submodules: listing.Submodules, TechVocabHash: reading.VocabHash,
	}
	for _, f := range reading.Findings {
		in.TechFindings = append(in.TechFindings, secsurface.Finding{Kind: string(f.Kind), Value: f.Value, Reason: f.Reason})
	}
	return secsurface.Resolve(r.packs.Packs, r.vocab, in)
}
