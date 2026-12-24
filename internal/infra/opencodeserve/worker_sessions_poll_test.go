package opencodeserve

import (
	"context"
	"strings"
	"testing"
	"time"
)

// One failed poll must not fail a live worker: only maxPollFailures in a row do.
func TestWorkerSessions_Await_FourFailedPollsThenSuccess_Continues(t *testing.T) {
	s := newStandInV2(t)
	a := newAdapter(t, s)
	a.pollRetry = time.Millisecond
	id, ms := openW1(t, a)
	s.mu.Lock()
	s.failActive = maxPollFailures - 1
	s.mu.Unlock()
	end, err := a.Await(context.Background(), "r", id, ms)
	if err != nil || end.Outcome != "succeeded" {
		t.Fatalf("Await after %d failed polls = %+v, %v; want succeeded", maxPollFailures-1, end, err)
	}
}

func TestWorkerSessions_Await_FiveFailedPolls_FailsNamingThePollError(t *testing.T) {
	s := newStandInV2(t)
	a := newAdapter(t, s)
	a.pollRetry = time.Millisecond
	id, ms := openW1(t, a)
	s.mu.Lock()
	s.failActive = maxPollFailures
	s.mu.Unlock()
	_, err := a.Await(context.Background(), "r", id, ms)
	if err == nil || !strings.Contains(err.Error(), "5 polls in a row failed") || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("Await after %d failed polls = %v; want an error that names the poll error (HTTP 503)", maxPollFailures, err)
	}
}

func TestWorkerSessions_Await_GoodPollResetsTheCount(t *testing.T) {
	s := newStandInV2(t)
	s.nextPolls = 100 // the run lasts long enough for the second burst to land in it
	a := newAdapter(t, s)
	a.pollRetry = time.Millisecond
	id, ms := openW1(t, a)
	// 4 failures, good polls (the run goes on), then 4 failures again: never 5 in a row.
	s.mu.Lock()
	s.failActive = maxPollFailures - 1
	s.mu.Unlock()
	go func() {
		time.Sleep(30 * time.Millisecond)
		s.mu.Lock()
		s.failActive = maxPollFailures - 1
		s.mu.Unlock()
	}()
	if end, err := a.Await(context.Background(), "r", id, ms); err != nil || end.Outcome != "succeeded" {
		t.Fatalf("Await = %+v, %v; want succeeded", end, err)
	}
}

func TestWorkerSessions_Await_SessionGone_FailsAtOnce(t *testing.T) {
	s := newStandInV2(t)
	s.nextPolls = 1 << 30
	a := newAdapter(t, s)
	id, ms := openW1(t, a)
	if err := a.Delete(context.Background(), "r", id); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := a.Await(context.Background(), "r", id, ms); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("Await of a deleted session = %v, want the 404 error", err)
	}
	if time.Since(start) > pollRetryBackoff {
		t.Fatal("a 4xx answer must not be retried")
	}
}
