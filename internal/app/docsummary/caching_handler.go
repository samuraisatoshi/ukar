package docsummary

import (
	"context"
	"fmt"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// IdentityFunc names the model and the prompt version that a request would use. It reads no source and calls no model.
type IdentityFunc func(req Request) (model, promptVersion string)

// CachingHandler wraps a Handler with the SummaryCache port. A hit skips the inner handler, so no model call runs.
type CachingHandler struct {
	inner    Handler
	cache    ds.SummaryCache
	identity IdentityFunc
}

var _ Handler = (*CachingHandler)(nil)

// NewCachingHandler needs the three arguments. A nil argument wraps ds.ErrInvalid and names the argument.
func NewCachingHandler(inner Handler, cache ds.SummaryCache, identity IdentityFunc) (*CachingHandler, error) {
	switch {
	case inner == nil:
		return nil, fmt.Errorf("%w: caching handler inner handler is nil", ds.ErrInvalid)
	case cache == nil:
		return nil, fmt.Errorf("%w: caching handler cache is nil", ds.ErrInvalid)
	case identity == nil:
		return nil, fmt.Errorf("%w: caching handler identity func is nil", ds.ErrInvalid)
	}
	return &CachingHandler{inner: inner, cache: cache, identity: identity}, nil
}

// Type is the type of the inner handler.
func (c *CachingHandler) Type() ds.SummaryType { return c.inner.Type() }

// Handle looks up the answer by key. A read error is an error, never a miss.
// On a miss it runs the inner handler and stores the answer. An inner error stores nothing.
func (c *CachingHandler) Handle(ctx context.Context, src ds.Source, req Request) (ds.Summary, error) {
	model, promptVersion := c.identity(req)
	key, err := ds.DeriveCacheKey(src.Hash(), c.inner.Type(), model, promptVersion, req.Lang, req.Need)
	if err != nil {
		return ds.Summary{}, c.fail("cache key for", src, err)
	}
	cached, hit, err := c.cache.Get(ctx, key)
	if err != nil {
		return ds.Summary{}, c.fail("cache read for", src, err)
	}
	// The same text under another ref is a miss: the answer holds refs of its own source.
	if hit && cached.Meta().SourceRef == src.Ref() {
		return cached, nil
	}
	sum, err := c.inner.Handle(ctx, src, req)
	if err != nil {
		return ds.Summary{}, c.fail("handle after a cache miss for", src, err)
	}
	if err := c.cache.Put(ctx, key, sum); err != nil {
		return ds.Summary{}, c.fail("cache write for", src, err)
	}
	return sum, nil
}

func (c *CachingHandler) fail(op string, src ds.Source, err error) error {
	return fmt.Errorf("docsummary: %s %s of %s: %w", op, c.inner.Type(), src.Ref(), err)
}
