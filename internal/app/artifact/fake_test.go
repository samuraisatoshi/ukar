package artifact

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/ref"
)

// memBlobs is an in-memory BlobStore that counts listings and reads and can block or fail on demand.
type memBlobs struct {
	mu          sync.Mutex
	meta        map[string]Meta
	texts       map[string]string
	orphans     map[string]Orphan
	quarantined map[string]string
	listCalls   int
	orphanCalls int
	readCalls   int
	failDeletes int
	readGate    chan struct{}
}

func newMem() *memBlobs {
	return &memBlobs{meta: map[string]Meta{}, texts: map[string]string{}, orphans: map[string]Orphan{},
		quarantined: map[string]string{}}
}

func (m *memBlobs) Write(meta Meta, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.meta[meta.ID], m.texts[meta.ID] = meta, text
	return nil
}

func (m *memBlobs) ReadText(id string) (string, error) {
	m.mu.Lock()
	m.readCalls++
	gate := m.readGate
	m.mu.Unlock()
	if gate != nil {
		<-gate
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.texts[id]
	if !ok {
		return "", ErrBlobNotFound
	}
	return v, nil
}

func (m *memBlobs) List() ([]Meta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listCalls++
	out := make([]Meta, 0, len(m.meta))
	for _, v := range m.meta {
		out = append(out, v)
	}
	return out, nil
}

func (m *memBlobs) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failDeletes > 0 {
		m.failDeletes--
		return errors.New("disk busy")
	}
	delete(m.meta, id)
	delete(m.texts, id)
	return nil
}

func (m *memBlobs) Quarantine(id, reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.quarantined[id] = reason
	delete(m.meta, id)
	delete(m.texts, id)
	return nil
}

func (m *memBlobs) Orphans() ([]Orphan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.orphanCalls++
	out := make([]Orphan, 0, len(m.orphans))
	for _, o := range m.orphans {
		out = append(out, o)
	}
	return out, nil
}

func (m *memBlobs) DeleteOrphan(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.orphans, name)
	return nil
}

func (m *memBlobs) counts() (int, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listCalls, m.orphanCalls
}

func (m *memBlobs) reads() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.readCalls
}

func (m *memBlobs) size() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.meta)
}

func (m *memBlobs) has(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.meta[id]
	return ok
}

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock() *fakeClock { return &fakeClock{now: time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newStore(t *testing.T, b BlobStore, opt Options) *Store {
	t.Helper()
	s, err := NewStore(b, opt)
	must(t, err)
	return s
}

func idOf(t *testing.T, r string) string {
	t.Helper()
	_, id, err := ref.Parse(r)
	must(t, err)
	return id
}

func readAll(s *Store, sc ref.Scope, id string, limit int) (string, error) {
	var b strings.Builder
	for off := 0; ; {
		c, err := s.Read(context.Background(), sc, id, off, limit)
		if err != nil {
			return "", err
		}
		b.WriteString(c.Text)
		if c.NextOffset == nil {
			return b.String(), nil
		}
		off = *c.NextOffset
	}
}

var owner = ref.Scope{WorkspaceID: "WS", SessionID: "S1"}

func scopeOf(ws string) ref.Scope { return ref.Scope{WorkspaceID: ws, SessionID: "S-" + ws} }
