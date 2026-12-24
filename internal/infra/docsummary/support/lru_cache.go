package support

import (
	"container/list"
	"context"
	"fmt"
	"sync"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// DefaultCacheEntries is the capacity of the cache that NewDefaultLRUCache builds.
const DefaultCacheEntries = 500

type cacheEntry struct {
	key     ds.CacheKey
	summary ds.Summary
}

// LRUCache is the SummaryCache adapter: an in-memory cache of bounded size that is safe for concurrent use.
// When it is full, the entry that was used least recently goes out. The front of the list is the newest.
type LRUCache struct {
	mu       sync.Mutex
	capacity int
	order    *list.List
	items    map[ds.CacheKey]*list.Element
}

var _ ds.SummaryCache = (*LRUCache)(nil)

// NewLRUCache builds a cache for at most capacity entries. A capacity below 1 wraps ds.ErrInvalid.
func NewLRUCache(capacity int) (*LRUCache, error) {
	if capacity < 1 {
		return nil, fmt.Errorf("lrucache: capacity %d is below 1: %w", capacity, ds.ErrInvalid)
	}
	return newLRUCache(capacity), nil
}

// NewDefaultLRUCache builds a cache for DefaultCacheEntries entries.
func NewDefaultLRUCache() *LRUCache { return newLRUCache(DefaultCacheEntries) }

func newLRUCache(capacity int) *LRUCache {
	return &LRUCache{capacity: capacity, order: list.New(), items: make(map[ds.CacheKey]*list.Element, capacity)}
}

// Get returns the summary of key. A hit moves the entry to the front. A miss is false with no error.
// A done context returns ctx.Err().
func (c *LRUCache) Get(ctx context.Context, key ds.CacheKey) (ds.Summary, bool, error) {
	if err := ctx.Err(); err != nil {
		return ds.Summary{}, false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return ds.Summary{}, false, nil
	}
	e, err := entryOf(el)
	if err != nil {
		return ds.Summary{}, false, fmt.Errorf("lrucache: get %s: %w", key, err)
	}
	c.order.MoveToFront(el)
	return e.summary, true, nil
}

// Put stores s under key. The same key replaces its value and the size stays. A new key in a full cache
// removes the least recently used entry. A done context returns ctx.Err().
func (c *LRUCache) Put(ctx context.Context, key ds.CacheKey, s ds.Summary) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		e, err := entryOf(el)
		if err != nil {
			return fmt.Errorf("lrucache: put %s: %w", key, err)
		}
		e.summary = s
		c.order.MoveToFront(el)
		return nil
	}
	if c.order.Len() >= c.capacity {
		if err := c.evictOldest(); err != nil {
			return fmt.Errorf("lrucache: put %s: %w", key, err)
		}
	}
	c.items[key] = c.order.PushFront(&cacheEntry{key: key, summary: s})
	return nil
}

// Len returns the number of entries.
func (c *LRUCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}

// evictOldest removes the back of the list. The caller holds the lock and the list is not empty.
func (c *LRUCache) evictOldest() error {
	back := c.order.Back()
	if back == nil {
		return fmt.Errorf("evict from an empty list with capacity %d", c.capacity)
	}
	e, err := entryOf(back)
	if err != nil {
		return err
	}
	delete(c.items, e.key)
	c.order.Remove(back)
	return nil
}

func entryOf(el *list.Element) (*cacheEntry, error) {
	e, ok := el.Value.(*cacheEntry)
	if !ok {
		return nil, fmt.Errorf("list element holds %T, want *cacheEntry", el.Value)
	}
	return e, nil
}
