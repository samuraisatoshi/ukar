package support

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// testKey builds a valid cache key from a number: 64 lower case hex characters.
func testKey(t *testing.T, n int) ds.CacheKey {
	t.Helper()
	k, err := ds.NewCacheKey(fmt.Sprintf("%064x", n))
	if err != nil {
		t.Fatalf("cache key %d: %v", n, err)
	}
	return k
}

// testSummary builds a valid sections answer. Two refs give two different summaries.
func testSummary(t *testing.T, ref string) ds.Summary {
	t.Helper()
	s, err := ds.NewSections(ds.Meta{SourceRef: ref, SourceHash: ds.HashOf("x")}, nil)
	if err != nil {
		t.Fatalf("summary %q: %v", ref, err)
	}
	return s
}

func mustPut(t *testing.T, c *LRUCache, key ds.CacheKey, s ds.Summary) {
	t.Helper()
	if err := c.Put(context.Background(), key, s); err != nil {
		t.Fatalf("put %s: %v", key, err)
	}
}

func mustHit(t *testing.T, c *LRUCache, key ds.CacheKey, want bool) {
	t.Helper()
	_, ok, err := c.Get(context.Background(), key)
	if err != nil {
		t.Fatalf("get %s: %v", key, err)
	}
	if ok != want {
		t.Fatalf("get %s: hit is %v, want %v", key, ok, want)
	}
}

func TestDefaultCacheEntriesIs500(t *testing.T) {
	if DefaultCacheEntries != 500 {
		t.Fatalf("DefaultCacheEntries is %d, want 500", DefaultCacheEntries)
	}
}

func TestNewDefaultLRUCacheHoldsDefaultCacheEntries(t *testing.T) {
	c := NewDefaultLRUCache()
	s := testSummary(t, "ref:file:a.md")
	for i := 0; i < DefaultCacheEntries+10; i++ {
		mustPut(t, c, testKey(t, i), s)
	}
	if got := c.Len(); got != DefaultCacheEntries {
		t.Fatalf("Len is %d, want %d", got, DefaultCacheEntries)
	}
}

func TestNewLRUCacheRejectsACapacityBelowOne(t *testing.T) {
	for _, capacity := range []int{0, -1} {
		c, err := NewLRUCache(capacity)
		if c != nil || !errors.Is(err, ds.ErrInvalid) {
			t.Errorf("capacity %d: got cache %v and error %v, want nil and ErrInvalid", capacity, c, err)
		}
	}
}

func TestNewLRUCacheCapacityOneKeepsTheNewestEntry(t *testing.T) {
	c, err := NewLRUCache(1)
	if err != nil {
		t.Fatalf("capacity 1: %v", err)
	}
	s := testSummary(t, "ref:file:a.md")
	mustPut(t, c, testKey(t, 1), s)
	mustPut(t, c, testKey(t, 2), s)
	mustHit(t, c, testKey(t, 1), false)
	mustHit(t, c, testKey(t, 2), true)
	if c.Len() != 1 {
		t.Fatalf("Len is %d, want 1", c.Len())
	}
}

func TestGetOnAnEmptyCacheIsAMissWithNoError(t *testing.T) {
	c := NewDefaultLRUCache()
	got, ok, err := c.Get(context.Background(), testKey(t, 1))
	if ok || err != nil {
		t.Fatalf("empty cache: got hit %v and error %v, want a miss and no error", ok, err)
	}
	if !reflect.DeepEqual(got, ds.Summary{}) {
		t.Fatalf("empty cache: got %+v, want the zero summary", got)
	}
}

func TestPutThenGetReturnsAnEqualSummary(t *testing.T) {
	c := NewDefaultLRUCache()
	want := testSummary(t, "ref:file:a.md")
	mustPut(t, c, testKey(t, 1), want)
	got, ok, err := c.Get(context.Background(), testKey(t, 1))
	if err != nil || !ok {
		t.Fatalf("get after put: hit %v, error %v", ok, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("get after put: got %+v, want %+v", got, want)
	}
}

func TestPutEvictsTheFirstEntryAtThe501stKey(t *testing.T) {
	c := NewDefaultLRUCache()
	s := testSummary(t, "ref:file:a.md")
	for i := 0; i <= DefaultCacheEntries; i++ {
		mustPut(t, c, testKey(t, i), s)
	}
	if got := c.Len(); got != DefaultCacheEntries {
		t.Fatalf("Len is %d, want %d", got, DefaultCacheEntries)
	}
	mustHit(t, c, testKey(t, 0), false)
	mustHit(t, c, testKey(t, 1), true)
	mustHit(t, c, testKey(t, DefaultCacheEntries), true)
}

func TestGetProtectsAKeyFromEviction(t *testing.T) {
	c := NewDefaultLRUCache()
	s := testSummary(t, "ref:file:a.md")
	for i := 0; i < DefaultCacheEntries; i++ {
		mustPut(t, c, testKey(t, i), s)
	}
	mustHit(t, c, testKey(t, 0), true) // key 0 is now the newest, key 1 the oldest
	mustPut(t, c, testKey(t, DefaultCacheEntries), s)
	mustHit(t, c, testKey(t, 0), true)
	mustHit(t, c, testKey(t, 1), false)
}

func TestPutOfTheSameKeyReplacesTheValueAndKeepsLen(t *testing.T) {
	c := NewDefaultLRUCache()
	first, second := testSummary(t, "ref:file:a.md"), testSummary(t, "ref:file:b.md")
	mustPut(t, c, testKey(t, 1), first)
	mustPut(t, c, testKey(t, 1), second)
	if c.Len() != 1 {
		t.Fatalf("Len is %d, want 1", c.Len())
	}
	got, _, err := c.Get(context.Background(), testKey(t, 1))
	if err != nil || !reflect.DeepEqual(got, second) {
		t.Fatalf("get after replace: got %+v and error %v, want %+v", got, err, second)
	}
}

func TestPutOfTheSameKeyProtectsItFromEviction(t *testing.T) {
	c, err := NewLRUCache(2)
	if err != nil {
		t.Fatalf("capacity 2: %v", err)
	}
	s := testSummary(t, "ref:file:a.md")
	mustPut(t, c, testKey(t, 1), s)
	mustPut(t, c, testKey(t, 2), s)
	mustPut(t, c, testKey(t, 1), s) // key 1 is the newest again
	mustPut(t, c, testKey(t, 3), s)
	mustHit(t, c, testKey(t, 1), true)
	mustHit(t, c, testKey(t, 2), false)
}

func TestLenCountsTheEntries(t *testing.T) {
	c := NewDefaultLRUCache()
	if c.Len() != 0 {
		t.Fatalf("new cache: Len is %d, want 0", c.Len())
	}
	s := testSummary(t, "ref:file:a.md")
	for i := 1; i <= 3; i++ {
		mustPut(t, c, testKey(t, i), s)
		if c.Len() != i {
			t.Fatalf("after %d puts: Len is %d", i, c.Len())
		}
	}
}

func TestGetAndPutReturnTheContextErrorWhenTheContextIsDone(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, stop := context.WithTimeout(context.Background(), 0)
	defer stop()
	c := NewDefaultLRUCache()
	s := testSummary(t, "ref:file:a.md")
	for name, ctx := range map[string]context.Context{"canceled": canceled, "expired": expired} {
		want := ctx.Err()
		if _, ok, err := c.Get(ctx, testKey(t, 1)); ok || !errors.Is(err, want) {
			t.Errorf("%s get: hit %v, error %v, want a miss and %v", name, ok, err, want)
		}
		if err := c.Put(ctx, testKey(t, 1), s); !errors.Is(err, want) {
			t.Errorf("%s put: error %v, want %v", name, err, want)
		}
	}
	if c.Len() != 0 {
		t.Fatalf("a done context stored an entry: Len is %d", c.Len())
	}
}

func TestGetAndPutAreSafeForConcurrentUse(t *testing.T) {
	const workers, keys, rounds, capacity = 8, 50, 400, 20
	c, err := NewLRUCache(capacity)
	if err != nil {
		t.Fatalf("capacity %d: %v", capacity, err)
	}
	keyOf := make([]ds.CacheKey, keys)
	for i := range keyOf {
		keyOf[i] = testKey(t, i)
	}
	s := testSummary(t, "ref:file:a.md")
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < rounds; i++ {
				key := keyOf[(w*7+i*3)%keys]
				if i%2 == 0 {
					if err := c.Put(context.Background(), key, s); err != nil {
						t.Errorf("worker %d put: %v", w, err)
					}
				} else if _, _, err := c.Get(context.Background(), key); err != nil {
					t.Errorf("worker %d get: %v", w, err)
				}
				_ = c.Len()
			}
		}(w)
	}
	wg.Wait()
	if got := c.Len(); got < 1 || got > capacity {
		t.Fatalf("Len is %d, want 1 to %d", got, capacity)
	}
}

// A list element of the wrong type cannot come from the API. These tests break the state on purpose.
func TestCorruptListElementIsAnErrorNotAPanic(t *testing.T) {
	key, s := testKey(t, 1), testSummary(t, "ref:file:a.md")
	corrupt := func(capacity int) *LRUCache {
		c := newLRUCache(capacity)
		c.items[key] = c.order.PushFront("not an entry")
		return c
	}
	if _, _, err := corrupt(2).Get(context.Background(), key); err == nil {
		t.Error("get of a corrupt element: want an error")
	}
	if err := corrupt(2).Put(context.Background(), key, s); err == nil {
		t.Error("put on a corrupt element: want an error")
	}
	if err := corrupt(1).Put(context.Background(), testKey(t, 2), s); err == nil {
		t.Error("eviction of a corrupt element: want an error")
	}
	if err := (&LRUCache{order: list.New(), items: map[ds.CacheKey]*list.Element{}}).Put(context.Background(), key, s); err == nil {
		t.Error("eviction from an empty list: want an error")
	}
}
