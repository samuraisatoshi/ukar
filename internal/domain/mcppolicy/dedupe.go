package mcppolicy

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
)

// VerifiedWindow is the maximum call gap for if_hash deduplication.
const VerifiedWindow = 10

// MaxKeysPerSession bounds per-session deduplication memory.
const MaxKeysPerSession = 500

// DedupeEntry remembers the call number, hash, and epoch of one verified read.
type DedupeEntry struct {
	Call  int
	Hash  string
	Epoch int
}

var keyExcluded = map[string]bool{
	"fresh":   true,
	"if_hash": true,
	"if_rev":  true,
}

// DedupeKey computes a stable 32-hex key excluding freshness and conditional args.
func DedupeKey(tool string, body map[string]any) string {
	filtered := make(map[string]any, len(body))
	for k, v := range body {
		if !keyExcluded[k] {
			filtered[k] = v
		}
	}
	sum := sha256.Sum256([]byte(tool + "\n" + CanonicalJSON(filtered)))
	return hex.EncodeToString(sum[:])[:32]
}

// IsUnchanged reports whether a core result confirms the object is unchanged.
func IsUnchanged(result any) bool {
	m, ok := result.(map[string]any)
	if !ok {
		return false
	}
	b, ok := m["unchanged"].(bool)
	return ok && b
}

// ExtractHash reads a content hash or revision string from a read result.
func ExtractHash(result any) string {
	m, ok := result.(map[string]any)
	if !ok {
		return ""
	}
	for _, k := range []string{"hash", "rev", "content_hash", "sha256"} {
		switch v := m[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case float64, int, int64:
			return fmt.Sprint(v)
		}
	}
	return ""
}

// VerifiedStub builds the compact unchanged stub returned to the agent.
func VerifiedStub(call int, hash string) map[string]any {
	if len(hash) > 64 {
		hash = hash[:64]
	}
	return map[string]any{
		"unchanged":    true,
		"same_as_call": call,
		"hash":         hash,
	}
}

type lruItem struct {
	key   string
	entry DedupeEntry
}

type sessionLRU struct {
	items map[string]*list.Element
	order *list.List
}

// DedupeStore is a concurrency-safe per-session LRU store for verified read hashes.
type DedupeStore struct {
	mu       sync.Mutex
	sessions map[string]*sessionLRU
}

// NewDedupeStore returns an empty DedupeStore.
func NewDedupeStore() *DedupeStore {
	return &DedupeStore{sessions: make(map[string]*sessionLRU)}
}

// Get returns the recorded entry for (session, key), if present.
func (s *DedupeStore) Get(session, key string) (DedupeEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lru, ok := s.sessions[session]
	if !ok {
		return DedupeEntry{}, false
	}
	elem, ok := lru.items[key]
	if !ok {
		return DedupeEntry{}, false
	}
	return elem.Value.(lruItem).entry, true
}

// Set inserts or refreshes (session, key) and evicts the oldest key past MaxKeysPerSession.
func (s *DedupeStore) Set(session, key string, entry DedupeEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lru, ok := s.sessions[session]
	if !ok {
		lru = &sessionLRU{
			items: make(map[string]*list.Element),
			order: list.New(),
		}
		s.sessions[session] = lru
	}
	if elem, exists := lru.items[key]; exists {
		lru.order.Remove(elem)
		delete(lru.items, key)
	}
	elem := lru.order.PushBack(lruItem{key: key, entry: entry})
	lru.items[key] = elem
	if lru.order.Len() > MaxKeysPerSession {
		oldest := lru.order.Front()
		if oldest != nil {
			lru.order.Remove(oldest)
			delete(lru.items, oldest.Value.(lruItem).key)
		}
	}
}
