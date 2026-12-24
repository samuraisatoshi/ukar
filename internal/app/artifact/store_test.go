package artifact

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/ref"
)

func TestStore_Put100KBPagedRejoined(t *testing.T) {
	s := newStore(t, newMem(), Options{Clock: newClock().Now})
	var b strings.Builder
	for i := 0; b.Len() < 100*1024; i++ {
		fmt.Fprintf(&b, "%06d saída do comando ✓\n", i)
	}
	r, err := s.Put(context.Background(), owner, "bash", b.String())
	must(t, err)
	if !strings.HasPrefix(r, "ref:art:") || len(idOf(t, r)) != 16 {
		t.Fatalf("ref shape %q", r)
	}
	got, err := readAll(s, owner, idOf(t, r), 0)
	must(t, err)
	if got != b.String() {
		t.Fatalf("rejoined %d bytes, want %d", len(got), b.Len())
	}
}

func TestStore_Access(t *testing.T) {
	s := newStore(t, newMem(), Options{Clock: newClock().Now})
	r, err := s.Put(context.Background(), owner, "t", "secret\n")
	must(t, err)
	noSession, err := s.Put(context.Background(), ref.Scope{WorkspaceID: "WS", WorkspaceOnly: true}, "t", "open\n")
	must(t, err)
	cases := []struct {
		name    string
		scope   ref.Scope
		id      string
		wantErr error
	}{
		{"owner", owner, idOf(t, r), nil},
		{"other workspace", ref.Scope{WorkspaceID: "OTHER", SessionID: "S1"}, idOf(t, r), ref.ErrForbidden},
		{"other session", ref.Scope{WorkspaceID: "WS", SessionID: "S2"}, idOf(t, r), ref.ErrForbidden},
		{"missing session header", ref.Scope{WorkspaceID: "WS"}, idOf(t, r), ref.ErrForbidden},
		{"sessionless ref, any session of the workspace", ref.Scope{WorkspaceID: "WS", SessionID: "S9"}, idOf(t, noSession), nil},
		{"sessionless ref, other workspace", ref.Scope{WorkspaceID: "X"}, idOf(t, noSession), ref.ErrForbidden},
		{"dangling well-formed id", owner, "0123456789abcdef", ref.ErrExpired},
		{"forged traversal id", owner, "../../etc/passwd", ref.ErrBadRef},
		{"forged uppercase id", owner, "0123456789ABCDEF", ref.ErrBadRef},
		{"forged short id", owner, "abc", ref.ErrBadRef},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.Read(context.Background(), tc.scope, tc.id, 0, 0)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
	if _, err := s.Put(context.Background(), ref.Scope{WorkspaceOnly: true}, "t", "x"); err == nil {
		t.Fatal("put without workspace must fail")
	}
	if _, err := s.Put(context.Background(), ref.Scope{WorkspaceID: "WS"}, "t", "x"); !errors.Is(err, ErrNoSession) {
		t.Fatalf("put without session and without WorkspaceOnly: %v, want ErrNoSession", err)
	}
}

func TestStore_TTL(t *testing.T) {
	clk := newClock()
	mem := newMem()
	s := newStore(t, mem, Options{Clock: clk.Now})
	r, err := s.Put(context.Background(), owner, "t", "x\n")
	must(t, err)
	clk.Add(24*time.Hour - time.Second)
	if _, err := s.Read(context.Background(), owner, idOf(t, r), 0, 0); err != nil {
		t.Fatalf("before TTL: %v", err)
	}
	clk.Add(time.Second)
	_, err = s.Read(context.Background(), owner, idOf(t, r), 0, 0)
	if !errors.Is(err, ref.ErrExpired) || err.Error() != "ref expired or unknown: repeat the original call" {
		t.Fatalf("at TTL: %v", err)
	}
	if mem.size() != 0 {
		t.Fatal("expired entry not dropped on access")
	}
	_, err = s.Put(context.Background(), owner, "t", "y\n")
	must(t, err)
	clk.Add(25 * time.Hour)
	must(t, s.Sweep(context.Background()))
	if n := mem.size(); n != 0 {
		t.Fatalf("sweep left %d entries", n)
	}
}

func TestStore_QuotaDropsOldestFirst(t *testing.T) {
	s := newStore(t, newMem(), Options{Clock: newClock().Now, MaxBytes: 30})
	var refs []string
	for i := 0; i < 3; i++ {
		r, err := s.Put(context.Background(), owner, "t", fmt.Sprintf("payload-%d\n", i))
		must(t, err)
		refs = append(refs, r)
	}
	r4, err := s.Put(context.Background(), owner, "t", "payload-3\n")
	must(t, err)
	if _, err := s.Read(context.Background(), owner, idOf(t, refs[0]), 0, 0); !errors.Is(err, ref.ErrExpired) {
		t.Fatalf("oldest should be evicted, got %v", err)
	}
	for _, r := range append(refs[1:], r4) {
		if _, err := s.Read(context.Background(), owner, idOf(t, r), 0, 0); err != nil {
			t.Fatalf("%s should survive: %v", r, err)
		}
	}
	if _, err := s.Put(context.Background(), owner, "t", strings.Repeat("z", 31)); err == nil {
		t.Fatal("payload over the whole quota must be refused")
	}
}

func TestStore_PutDoesNotListAfterOpen(t *testing.T) {
	clk := newClock()
	mem := newMem()
	s := newStore(t, mem, Options{Clock: clk.Now, MaxBytes: 100})
	for i := 0; i < 50; i++ {
		clk.Add(2 * time.Minute) // past SweepEvery, so the in-memory expiry runs too
		_, err := s.Put(context.Background(), owner, "t", fmt.Sprintf("payload-%03d\n", i))
		must(t, err)
	}
	if lists, orphans := mem.counts(); lists != 1 || orphans != 1 {
		t.Fatalf("Put listed the store: List=%d Orphans=%d, want 1 and 1 (open only)", lists, orphans)
	}
	if mem.size() > 100/14+1 {
		t.Fatalf("quota not kept by the index: %d entries", mem.size())
	}
}

func TestStore_IndexLoadedAtOpen(t *testing.T) {
	clk := newClock()
	mem := newMem()
	first := newStore(t, mem, Options{Clock: clk.Now, MaxBytes: 20})
	r, err := first.Put(context.Background(), owner, "t", "0123456789")
	must(t, err)
	second := newStore(t, mem, Options{Clock: clk.Now, MaxBytes: 20})
	if got, err := readAll(second, owner, idOf(t, r), 0); err != nil || got != "0123456789" {
		t.Fatalf("reopened store lost the entry: %q %v", got, err)
	}
	clk.Add(time.Second)
	_, err = second.Put(context.Background(), owner, "t", "abcdefghijk")
	must(t, err)
	if _, err := second.Read(context.Background(), owner, idOf(t, r), 0, 0); !errors.Is(err, ref.ErrExpired) {
		t.Fatalf("loaded entry must count in the quota and be evicted: %v", err)
	}
}

func TestStore_OrphansCountAndJanitorDrops(t *testing.T) {
	clk := newClock()
	mem := newMem()
	mem.orphans[".tmp-old"] = Orphan{Name: ".tmp-old", Size: 40, Modified: clk.Now().Add(-2 * time.Hour)}
	mem.orphans["00000000000000aa.txt"] = Orphan{Name: "00000000000000aa.txt", Size: 30, Modified: clk.Now().Add(-10 * time.Minute)}
	s := newStore(t, mem, Options{Clock: clk.Now, MaxBytes: 100})
	if _, err := s.Put(context.Background(), owner, "t", strings.Repeat("a", 31)); err == nil {
		t.Fatal("orphan bytes (70) must count in the quota of 100")
	}
	must(t, s.Sweep(context.Background()))
	if _, ok := mem.orphans[".tmp-old"]; ok {
		t.Fatal("orphan older than 1 h not deleted")
	}
	if _, ok := mem.orphans["00000000000000aa.txt"]; !ok {
		t.Fatal("orphan younger than 1 h deleted")
	}
	_, err := s.Put(context.Background(), owner, "t", strings.Repeat("a", 70))
	must(t, err)
	if _, err := s.Put(context.Background(), owner, "t", "b"); err != nil {
		t.Fatalf("eviction should free room: %v", err)
	}
	clk.Add(time.Hour)
	must(t, s.Sweep(context.Background()))
	if len(mem.orphans) != 0 {
		t.Fatalf("orphans left after grace: %v", mem.orphans)
	}
}

func TestStore_DanglingTextAndCorruption(t *testing.T) {
	mem := newMem()
	s := newStore(t, mem, Options{Clock: newClock().Now})
	put := func(text string) string {
		r, err := s.Put(context.Background(), owner, "t", text)
		must(t, err)
		return idOf(t, r)
	}
	gone, sizeBad, shaBad := put("x\n"), put("y\n"), put("z\n")
	mem.mu.Lock()
	delete(mem.texts, gone)
	mem.texts[sizeBad] = "longer\n"
	mem.texts[shaBad] = "Z\n"
	mem.mu.Unlock()
	if _, err := s.Read(context.Background(), owner, gone, 0, 0); !errors.Is(err, ref.ErrExpired) || mem.has(gone) {
		t.Fatalf("dangling text: err %v, meta left %v", err, mem.has(gone))
	}
	for id, reason := range map[string]string{sizeBad: "size", shaBad: "sha256"} {
		_, err := s.Read(context.Background(), owner, id, 0, 0)
		if err == nil || errors.Is(err, ref.ErrExpired) || !strings.Contains(mem.quarantined[id], reason) {
			t.Fatalf("%s mismatch must quarantine with a distinct error: %v (%q)", reason, err, mem.quarantined[id])
		}
		if _, err := s.Read(context.Background(), owner, id, 0, 0); !errors.Is(err, ref.ErrExpired) {
			t.Fatalf("quarantined ref must leave the index: %v", err)
		}
	}
}

func TestStore_ConcurrentPutRead(t *testing.T) {
	s := newStore(t, newMem(), Options{MaxBytes: 4096})
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for w := 0; w < 16; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				text := fmt.Sprintf("w%d-i%d\nsecond\n", w, i)
				r, err := s.Put(context.Background(), owner, "t", text)
				if err != nil {
					errs <- err
					return
				}
				_, id, _ := ref.Parse(r)
				got, err := readAll(s, owner, id, 1)
				if err != nil && !errors.Is(err, ref.ErrExpired) {
					errs <- err
					return
				}
				if err == nil && got != text {
					errs <- fmt.Errorf("got %q want %q", got, text)
					return
				}
			}
		}(w)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			if err := s.Sweep(context.Background()); err != nil {
				errs <- err
				return
			}
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestStore_JanitorStopsOnCancel(t *testing.T) {
	clk := newClock()
	mem := newMem()
	s := newStore(t, mem, Options{Clock: clk.Now})
	_, err := s.Put(context.Background(), owner, "t", "x\n")
	must(t, err)
	clk.Add(48 * time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.RunJanitor(ctx, time.Millisecond, func(e error) { t.Error(e) }); close(done) }()
	deadline := time.Now().Add(2 * time.Second)
	for mem.size() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("janitor did not sweep")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
}

func TestStore_UnavailableFailsLoudly(t *testing.T) {
	cause := errors.New("mkdir denied")
	s := Unavailable(cause)
	if _, err := s.Put(context.Background(), owner, "t", "x"); !errors.Is(err, cause) || !errors.Is(err, ref.ErrUnavailable) {
		t.Fatalf("put: %v", err)
	}
	if _, err := s.Read(context.Background(), owner, "0123456789abcdef", 0, 0); !errors.Is(err, cause) {
		t.Fatalf("read: %v", err)
	}
	if err := s.Sweep(context.Background()); !errors.Is(err, cause) {
		t.Fatalf("sweep: %v", err)
	}
}
