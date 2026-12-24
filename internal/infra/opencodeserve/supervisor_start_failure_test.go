package opencodeserve

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// pageCommandRunner starts a fake process and serves the web page (200 text/html)
// on every path of its port: what opencode v2.3.0 answers to the old API paths.
type pageCommandRunner struct {
	fakeCommandRunner
	listenerMu sync.Mutex
	listeners  []net.Listener
}

func (f *pageCommandRunner) Start(name string, args []string, dir string, env []string) (processHandle, error) {
	h, err := f.fakeCommandRunner.Start(name, args, dir, env)
	if err != nil {
		return nil, err
	}
	l, listenErr := net.Listen("tcp", "127.0.0.1:"+portFromArgs(args))
	if listenErr != nil {
		return nil, listenErr
	}
	f.listenerMu.Lock()
	f.listeners = append(f.listeners, l)
	f.listenerMu.Unlock()
	go func() {
		_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<!doctype html><html></html>"))
		}))
	}()
	return h, nil
}

func (f *pageCommandRunner) close() {
	f.listenerMu.Lock()
	defer f.listenerMu.Unlock()
	for _, l := range f.listeners {
		_ = l.Close()
	}
}

// A server that answers with a page is not ready. The error names the path and
// the server version, the process is killed, no run stays registered, and the
// run id is free for a retry.
func TestSupervisor_StartServer_ServerAnswersWithPage_FailsCleanly(t *testing.T) {
	runner := &pageCommandRunner{}
	defer runner.close()
	s := newSupervisorForTest(runner)

	_, _, err := s.StartServer(context.Background(), "run-page")
	var ce *ContractError
	if !errors.As(err, &ce) {
		t.Fatalf("want a ContractError in the chain, got %T %v", err, err)
	}
	for _, want := range []string{"GET /api/session", "text/html", "opencode vTEST"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
	if runner.handle == nil || runner.handle.killCount != 1 {
		t.Error("the process started for the failed run must be killed exactly once")
	}
	if got := s.ActiveRuns(); len(got) != 0 {
		t.Errorf("no run may stay registered after a failed start, got %v", got)
	}
	if _, _, err := s.StartServer(context.Background(), "run-page"); errors.Is(err, ErrRunAlreadyStarted) {
		t.Error("the run id must be free for a retry after a failed start")
	}
}

// If the version cannot be read, no process starts: the binary is unusable.
func TestSupervisor_StartServer_VersionUnreadable_StartsNoProcess(t *testing.T) {
	runner := &fakeCommandRunner{}
	s := newSupervisorForTest(runner)
	s.readVersion = func(context.Context, string) (string, error) { return "", errors.New("no such binary") }

	_, _, err := s.StartServer(context.Background(), "run-nover")
	if err == nil || !strings.Contains(err.Error(), "no such binary") {
		t.Fatalf("want the version error, got %v", err)
	}
	if runner.calls() != 0 {
		t.Errorf("no process may start when the version is unreadable, got %d start(s)", runner.calls())
	}
}
