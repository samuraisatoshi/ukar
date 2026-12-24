package docsummary

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

var cacheErrCause = errors.New("disk failed")

func TestCachingHandlerHitSkipsInner(t *testing.T) {
	src := cacheSource(t, "alpha beta\n")
	st := cacheMakeStack(t, src)
	first, err := st.hand.Handle(context.Background(), src, cacheRequest())
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.hand.Handle(context.Background(), src, cacheRequest())
	if err != nil {
		t.Fatal(err)
	}
	if n := len(st.inner.got); n != 1 {
		t.Fatalf("the inner handler ran %d times, want 1", n)
	}
	if st.cache.gets != 2 || st.cache.puts != 1 {
		t.Fatalf("cache calls: %d gets and %d puts, want 2 and 1", st.cache.gets, st.cache.puts)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("the cached answer differs: %+v and %+v", first, second)
	}
}

func TestCachingHandlerOneChangedByteIsAMiss(t *testing.T) {
	a, b := cacheSource(t, "alpha beta\n"), cacheSource(t, "alpha betb\n")
	st := cacheMakeStack(t, a)
	for _, src := range []ds.Source{a, b, a} {
		if _, err := st.hand.Handle(context.Background(), src, cacheRequest()); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(st.inner.got); n != 2 {
		t.Fatalf("the inner handler ran %d times, want 2: the third call must hit", n)
	}
	if len(st.cache.store) != 2 {
		t.Fatalf("the cache holds %d answers, want 2", len(st.cache.store))
	}
}

func TestCachingHandlerOtherInputIsAMiss(t *testing.T) {
	cases := []struct {
		name   string
		change func(req *Request, id *cacheIdent)
	}{
		{"need", func(r *Request, _ *cacheIdent) { r.Need = "other need" }},
		{"language", func(r *Request, _ *cacheIdent) { r.Lang = "pt" }},
		{"model", func(_ *Request, id *cacheIdent) { id.model = "other-model" }},
		{"prompt version", func(_ *Request, id *cacheIdent) { id.prompt = "v2" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := cacheSource(t, "alpha beta\n")
			st := cacheMakeStack(t, src)
			req := cacheRequest()
			if _, err := st.hand.Handle(context.Background(), src, req); err != nil {
				t.Fatal(err)
			}
			tc.change(&req, st.ident)
			if _, err := st.hand.Handle(context.Background(), src, req); err != nil {
				t.Fatal(err)
			}
			if n := len(st.inner.got); n != 2 {
				t.Fatalf("the inner handler ran %d times, want 2", n)
			}
			if len(st.cache.store) != 2 {
				t.Fatalf("the cache holds %d answers, want 2", len(st.cache.store))
			}
		})
	}
}

func TestCachingHandlerLanguageCaseIsAHit(t *testing.T) {
	src := cacheSource(t, "alpha beta\n")
	st := cacheMakeStack(t, src)
	upper := cacheRequest()
	upper.Lang = " EN "
	for _, req := range []Request{cacheRequest(), upper} {
		if _, err := st.hand.Handle(context.Background(), src, req); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(st.inner.got); n != 1 {
		t.Fatalf("the inner handler ran %d times, want 1", n)
	}
}

func TestCachingHandlerGetErrorIsNotAMiss(t *testing.T) {
	src := cacheSource(t, "alpha beta\n")
	st := cacheMakeStack(t, src)
	st.cache.getErr = cacheErrCause
	_, err := st.hand.Handle(context.Background(), src, cacheRequest())
	if !errors.Is(err, cacheErrCause) {
		t.Fatalf("want the cache cause in %v", err)
	}
	for _, want := range []string{"cache read", "overview", src.Ref()} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q must name %q", err, want)
		}
	}
	if len(st.inner.got) != 0 || st.cache.puts != 0 {
		t.Fatalf("a read error ran the inner handler %d times and wrote %d answers", len(st.inner.got), st.cache.puts)
	}
}

func TestCachingHandlerPutErrorPropagates(t *testing.T) {
	src := cacheSource(t, "alpha beta\n")
	st := cacheMakeStack(t, src)
	st.cache.putErr = cacheErrCause
	_, err := st.hand.Handle(context.Background(), src, cacheRequest())
	if !errors.Is(err, cacheErrCause) {
		t.Fatalf("want the cache cause in %v", err)
	}
	for _, want := range []string{"cache write", "overview", src.Ref()} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q must name %q", err, want)
		}
	}
	if len(st.cache.store) != 0 {
		t.Fatalf("the cache holds %d answers after a write error", len(st.cache.store))
	}
}

func TestCachingHandlerInnerErrorStoresNothing(t *testing.T) {
	src := cacheSource(t, "alpha beta\n")
	st := cacheMakeStack(t, src)
	st.inner.err = cacheErrCause
	_, err := st.hand.Handle(context.Background(), src, cacheRequest())
	if !errors.Is(err, cacheErrCause) {
		t.Fatalf("want the inner cause in %v", err)
	}
	if st.cache.puts != 0 || len(st.cache.store) != 0 {
		t.Fatalf("an inner error wrote %d answers", st.cache.puts)
	}
	st.inner.err = nil
	if _, err := st.hand.Handle(context.Background(), src, cacheRequest()); err != nil {
		t.Fatal(err)
	}
	if n := len(st.inner.got); n != 2 {
		t.Fatalf("the inner handler ran %d times, want 2: the failure must not be cached", n)
	}
}

func TestCachingHandlerKeyErrorStopsBeforeTheCache(t *testing.T) {
	st := cacheMakeStack(t, cacheSource(t, "alpha beta\n"))
	_, err := st.hand.Handle(context.Background(), ds.Source{}, cacheRequest())
	if !errors.Is(err, ds.ErrInvalid) || !strings.Contains(err.Error(), "cache key") {
		t.Fatalf("want a cache key error that wraps ErrInvalid, got %v", err)
	}
	if st.cache.gets != 0 || len(st.inner.got) != 0 {
		t.Fatalf("a key error reached the cache %d times and the inner handler %d times", st.cache.gets, len(st.inner.got))
	}
}

func TestNewCachingHandlerRejectsNil(t *testing.T) {
	inner, cache, ident := Handler(&fakeHandler{typ: ds.TypeOverview}), ds.SummaryCache(cacheMakeFake()), IdentityFunc((&cacheIdent{}).fn)
	cases := []struct {
		name  string
		inner Handler
		cache ds.SummaryCache
		ident IdentityFunc
	}{
		{"inner handler", nil, cache, ident},
		{"cache", inner, nil, ident},
		{"identity func", inner, cache, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, err := NewCachingHandler(tc.inner, tc.cache, tc.ident)
			if h != nil || !errors.Is(err, ds.ErrInvalid) || !strings.Contains(err.Error(), tc.name) {
				t.Fatalf("want a nil handler and an ErrInvalid error that names %q, got %v and %v", tc.name, h, err)
			}
		})
	}
	if h, err := NewCachingHandler(inner, cache, ident); err != nil || h == nil {
		t.Fatalf("valid arguments: %v, %v", h, err)
	}
}

func TestCachingHandlerTypePassthrough(t *testing.T) {
	for _, typ := range []ds.SummaryType{ds.TypeOverview, ds.TypeSections, ds.TypeFit} {
		h, err := NewCachingHandler(&fakeHandler{typ: typ}, cacheMakeFake(), (&cacheIdent{}).fn)
		if err != nil {
			t.Fatal(err)
		}
		if h.Type() != typ {
			t.Fatalf("Type() is %q, want %q", h.Type(), typ)
		}
	}
}

func TestCachingHandlerPassesRequestToIdentity(t *testing.T) {
	src := cacheSource(t, "alpha beta\n")
	inner := &fakeHandler{typ: ds.TypeOverview, sum: overviewSummary(t, src)}
	var seen []Request
	identity := func(r Request) (string, string) {
		seen = append(seen, r)
		return "m-" + r.ModelRole, "v1"
	}
	h, err := NewCachingHandler(inner, cacheMakeFake(), identity)
	if err != nil {
		t.Fatal(err)
	}
	req := cacheRequest()
	req.ModelRole = "fast"
	if _, err := h.Handle(context.Background(), src, req); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0] != req {
		t.Fatalf("identity saw %+v, want [%+v]", seen, req)
	}
}

func TestCachingHandlerInsideService(t *testing.T) {
	src := cacheSource(t, "alpha beta\n")
	st := cacheMakeStack(t, src)
	reader := &fakeReader{sources: map[string]ds.Source{"docs/a.md": src}}
	svc, err := NewService(reader, st.hand)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := svc.Summarize(context.Background(), cacheRequest()); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(st.inner.got); n != 1 {
		t.Fatalf("the inner handler ran %d times through the service, want 1", n)
	}
}
