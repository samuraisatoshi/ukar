// Package ref resolves wire references of the form ref:<kind>:<id> to pages of text.
// Contract v1 (CD-UKAR-RECEIPT-REFERENCE-CONTRACT): paging by lines, access bound to workspace and session.
package ref

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
)

// Prefix is the fixed first segment of every reference.
const Prefix = "ref"

var (
	// ErrBadRef marks a malformed reference or id (HTTP 400).
	ErrBadRef = errors.New("ref: malformed reference")
	// ErrUnknownRef marks an unknown kind or a missing target (HTTP 404).
	ErrUnknownRef = errors.New("ref: unknown reference")
	// ErrExpired marks a dangling or expired stored payload (HTTP 404).
	ErrExpired = errors.New("ref expired or unknown: repeat the original call")
	// ErrForbidden marks a reference read from another workspace or session (HTTP 403).
	ErrForbidden = errors.New("ref: access denied for this workspace or session")
	// ErrUnavailable marks a backing store that did not open (HTTP 503).
	ErrUnavailable = errors.New("ref: reference store unavailable")
)

// Scope is the caller identity a reference is bound to.
type Scope struct {
	WorkspaceID string
	SessionID   string
	// WorkspaceOnly allows a Put with no session: the ref is then readable by every session of the workspace.
	// A Put with no session and no WorkspaceOnly is refused; a non-empty SessionID always binds to that session.
	WorkspaceOnly bool
}

// Chunk is one page of a referenced text; LineCut and NextChar mark a page cut inside line *NextOffset.
type Chunk struct {
	Text       string
	TotalLines int
	NextOffset *int
	LineCut    bool
	NextChar   *int
}

// Page selects a page: Offset in lines, CharOffset in characters (runes) inside line Offset.
type Page struct {
	Offset     int
	CharOffset int
	Limit      int
}

// Resolver reads one kind of reference.
type Resolver interface {
	Kind() string
	Read(ctx context.Context, scope Scope, id string, offset, limit int) (Chunk, error)
}

// Parse splits ref:<kind>:<id>; the id may itself contain colons.
func Parse(ref string) (kind, id string, err error) {
	parts := strings.SplitN(strings.TrimSpace(ref), ":", 3)
	if len(parts) != 3 || parts[0] != Prefix || parts[1] == "" || parts[2] == "" {
		return "", "", fmt.Errorf("%w: %q (want ref:<kind>:<id>)", ErrBadRef, ref)
	}
	return parts[1], parts[2], nil
}

// Format builds ref:<kind>:<id>.
func Format(kind, id string) string {
	return Prefix + ":" + kind + ":" + id
}

// Registry dispatches a reference to the resolver of its kind.
type Registry struct {
	mu        sync.RWMutex
	resolvers map[string]Resolver
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{resolvers: map[string]Resolver{}}
}

// Register adds r; a second resolver for the same kind is a wiring bug and panics.
func (g *Registry) Register(r Resolver) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, dup := g.resolvers[r.Kind()]; dup {
		panic(fmt.Sprintf("ref: resolver for kind %q registered twice", r.Kind()))
	}
	g.resolvers[r.Kind()] = r
}

// Resolve reads one page from line offset; it is ResolvePage with CharOffset 0.
func (g *Registry) Resolve(ctx context.Context, scope Scope, ref string, offset, limit int) (Chunk, error) {
	return g.ResolvePage(ctx, scope, ref, Page{Offset: offset, Limit: limit})
}

// ResolvePage reads one page through the resolver of the ref's kind, then applies the character cap.
func (g *Registry) ResolvePage(ctx context.Context, scope Scope, ref string, p Page) (Chunk, error) {
	kind, id, err := Parse(ref)
	if err != nil {
		return Chunk{}, err
	}
	if p.Offset < 0 || p.CharOffset < 0 {
		return Chunk{}, fmt.Errorf("%w: offset %d and char_offset %d must be >= 0", ErrBadRef, p.Offset, p.CharOffset)
	}
	g.mu.RLock()
	r, ok := g.resolvers[kind]
	g.mu.RUnlock()
	if !ok {
		return Chunk{}, fmt.Errorf("%w: no resolver for kind %q", ErrUnknownRef, kind)
	}
	c, err := r.Read(ctx, scope, id, p.Offset, EffectiveLimit(p.Limit))
	if err != nil {
		return Chunk{}, err
	}
	return CapChars(c, p.Offset, p.CharOffset)
}
