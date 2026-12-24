package artifact

import (
	"container/list"
	"sync"
)

// lineCache keeps the split lines of the last read payloads (LRU, bounded by count and bytes).
type lineCache struct {
	mu         sync.Mutex
	maxEntries int
	maxBytes   int64
	bytes      int64
	ll         *list.List
	items      map[string]*list.Element
}

type cacheEntry struct {
	id    string
	sha   string
	lines []string
	size  int64
}

func newLineCache(maxEntries int, maxBytes int64) *lineCache {
	return &lineCache{maxEntries: maxEntries, maxBytes: maxBytes, ll: list.New(), items: map[string]*list.Element{}}
}

// get returns the lines of id only when the cached sha256 matches.
func (c *lineCache) get(id, sha string) ([]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[id]
	if !ok || el.Value.(*cacheEntry).sha != sha {
		return nil, false
	}
	c.ll.MoveToFront(el)
	return el.Value.(*cacheEntry).lines, true
}

func (c *lineCache) put(id, sha string, lines []string, size int64) {
	if size > c.maxBytes || c.maxEntries <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.removeLocked(id)
	c.items[id] = c.ll.PushFront(&cacheEntry{id: id, sha: sha, lines: lines, size: size})
	c.bytes += size
	for c.ll.Len() > c.maxEntries || c.bytes > c.maxBytes {
		c.removeLocked(c.ll.Back().Value.(*cacheEntry).id)
	}
}

func (c *lineCache) remove(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.removeLocked(id)
}

func (c *lineCache) removeLocked(id string) {
	el, ok := c.items[id]
	if !ok {
		return
	}
	c.bytes -= el.Value.(*cacheEntry).size
	c.ll.Remove(el)
	delete(c.items, id)
}
