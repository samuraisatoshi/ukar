package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseSwarmWorkerTimeout(t *testing.T) {
	cases := []struct {
		raw     string
		want    time.Duration
		wantErr bool
	}{
		{"", 45 * time.Minute, false},
		{"  ", 45 * time.Minute, false},
		{"90s", 90 * time.Second, false},
		{"2h", 2 * time.Hour, false},
		{"45", 0, true},
		{"soon", 0, true},
		{"0s", 0, true},
		{"-5m", 0, true},
	}
	for _, c := range cases {
		got, err := parseSwarmWorkerTimeout(func(k string) string {
			if k != swarmWorkerTimeoutEnv {
				t.Fatalf("read %q, want %q", k, swarmWorkerTimeoutEnv)
			}
			return c.raw
		})
		if c.wantErr {
			if err == nil || !strings.Contains(err.Error(), "UKAR_SWARM_WORKER_TIMEOUT") {
				t.Errorf("%q: error %v, want one that names UKAR_SWARM_WORKER_TIMEOUT", c.raw, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%q: got %v, %v; want %v", c.raw, got, err, c.want)
		}
	}
}
