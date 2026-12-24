package artifact

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/ref"
)

func TestStore_ItemCap8MB(t *testing.T) {
	s := newStore(t, newMem(), Options{})
	_, err := s.Put(context.Background(), owner, "t", strings.Repeat("a", 8<<20+1))
	if !errors.Is(err, ErrTooLarge) || !strings.Contains(err.Error(), "max 8 MB") {
		t.Fatalf("8 MB + 1 byte: %v, want ErrTooLarge", err)
	}
	if _, err := s.Put(context.Background(), owner, "t", strings.Repeat("a", 8<<20)); err != nil {
		t.Fatalf("exactly 8 MB must pass: %v", err)
	}
}

func TestStore_Paging7MBReadsTheFileOnce(t *testing.T) {
	mem := newMem()
	s := newStore(t, mem, Options{})
	var b strings.Builder
	for i := 0; b.Len() < 7<<20; i++ {
		fmt.Fprintf(&b, "%07d payload line for the paging cost test\n", i)
	}
	r, err := s.Put(context.Background(), owner, "t", b.String())
	must(t, err)
	got, err := readAll(s, owner, idOf(t, r), ref.MaxLimit)
	must(t, err)
	if got != b.String() {
		t.Fatalf("rejoined %d bytes, want %d", len(got), b.Len())
	}
	if n := mem.reads(); n != 1 {
		t.Fatalf("paging read the file %d times, want 1", n)
	}
}

func TestStore_CacheIsBoundedLRU(t *testing.T) {
	mem := newMem()
	s := newStore(t, mem, Options{CacheEntries: 2})
	var ids []string
	for i := 0; i < 3; i++ {
		r, err := s.Put(context.Background(), owner, "t", fmt.Sprintf("p%d\n", i))
		must(t, err)
		ids = append(ids, idOf(t, r))
	}
	for _, id := range []string{ids[0], ids[1], ids[0], ids[2], ids[0], ids[1]} {
		_, err := s.Read(context.Background(), owner, id, 0, 0)
		must(t, err)
	}
	// Reads: 0 miss, 1 miss, 0 hit, 2 miss (drops 1), 0 hit, 1 miss.
	if n := mem.reads(); n != 4 {
		t.Fatalf("file reads = %d, want 4", n)
	}
}

func TestStore_SlowReadDoesNotBlockPut(t *testing.T) {
	mem := newMem()
	s := newStore(t, mem, Options{})
	r, err := s.Put(context.Background(), owner, "t", "slow\n")
	must(t, err)
	gate := make(chan struct{})
	mem.mu.Lock()
	mem.readGate = gate
	mem.mu.Unlock()
	readDone := make(chan error, 1)
	go func() {
		_, err := s.Read(context.Background(), owner, idOf(t, r), 0, 0)
		readDone <- err
	}()
	for mem.reads() == 0 {
		time.Sleep(time.Millisecond)
	}
	putDone := make(chan error, 1)
	go func() {
		_, err := s.Put(context.Background(), owner, "t", "fast\n")
		putDone <- err
	}()
	select {
	case err := <-putDone:
		must(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("Put blocked behind a slow Read")
	}
	close(gate)
	must(t, <-readDone)
}

func TestStore_WorkspaceShareEvictsOnlyOwnRefs(t *testing.T) {
	s := newStore(t, newMem(), Options{Clock: newClock().Now, WorkspaceShare: 30, MaxBytes: 1000})
	put := func(ws string, i int) string {
		r, err := s.Put(context.Background(), scopeOf(ws), "t", fmt.Sprintf("%s-item-%d\n", ws, i))
		must(t, err)
		return idOf(t, r)
	}
	b0, b1 := put("B", 0), put("B", 1)
	var a []string
	for i := 0; i < 6; i++ {
		a = append(a, put("A", i))
	}
	for _, id := range []string{b0, b1} {
		if _, err := s.Read(context.Background(), scopeOf("B"), id, 0, 0); err != nil {
			t.Fatalf("B ref evicted by A: %v", err)
		}
	}
	for i, id := range a {
		_, err := s.Read(context.Background(), scopeOf("A"), id, 0, 0)
		if wantGone := i < 3; wantGone != errors.Is(err, ref.ErrExpired) {
			t.Fatalf("A item %d: err %v, want evicted=%v", i, err, wantGone)
		}
	}
}

func TestStore_GlobalOverflowEvictsTheBiggestWorkspace(t *testing.T) {
	s := newStore(t, newMem(), Options{Clock: newClock().Now, WorkspaceShare: 30, MaxBytes: 50})
	put := func(ws string) string {
		r, err := s.Put(context.Background(), scopeOf(ws), "t", "0123456789")
		must(t, err)
		return idOf(t, r)
	}
	a := []string{put("A"), put("A"), put("A")}
	b := []string{put("B"), put("B")}
	b = append(b, put("B")) // 60 > 50: A holds the most bytes, so A's oldest goes
	if _, err := s.Read(context.Background(), scopeOf("A"), a[0], 0, 0); !errors.Is(err, ref.ErrExpired) {
		t.Fatalf("oldest ref of the biggest workspace must go: %v", err)
	}
	for _, id := range append(a[1:], b...) {
		ws := "A"
		if strings.Contains(strings.Join(b, ","), id) {
			ws = "B"
		}
		if _, err := s.Read(context.Background(), scopeOf(ws), id, 0, 0); err != nil {
			t.Fatalf("%s ref %s must survive: %v", ws, id, err)
		}
	}
}

func TestStore_FailedDeleteSelfHeals(t *testing.T) {
	mem := newMem()
	s := newStore(t, mem, Options{Clock: newClock().Now, MaxBytes: 20})
	put := func(text string) string {
		r, err := s.Put(context.Background(), owner, "t", text)
		must(t, err)
		return idOf(t, r)
	}
	first := put("aaaaaaaaaa")
	put("bbbbbbbbbb")
	mem.mu.Lock()
	mem.failDeletes = 1
	mem.mu.Unlock()
	put("cccccccccc") // evicts first; its delete fails
	put("dddddddddd") // a later Put must not fail because of the old failed delete
	if _, err := s.Read(context.Background(), owner, first, 0, 0); !errors.Is(err, ref.ErrExpired) {
		t.Fatalf("failed delete must still drop the index entry: %v", err)
	}
	if !mem.has(first) {
		t.Fatal("fake should still hold the file whose delete failed")
	}
	must(t, s.Sweep(context.Background()))
	if mem.has(first) {
		t.Fatal("janitor did not retry the failed delete")
	}
}
