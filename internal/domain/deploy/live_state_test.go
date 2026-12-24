package deploy

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLiveServiceConfig_EffectiveState(t *testing.T) {
	cases := []struct {
		name string
		live LiveServiceConfig
		want LiveState
	}{
		{"legacy found", LiveServiceConfig{Found: true}, LiveStateRead},
		{"legacy not found", LiveServiceConfig{Found: false}, LiveStateNotFound},
		{"explicit job", LiveServiceConfig{State: LiveStateJobExistsNotRead}, LiveStateJobExistsNotRead},
		{"explicit read-error", LiveServiceConfig{State: LiveStateReadError}, LiveStateReadError},
		{"explicit state wins over found", LiveServiceConfig{Found: true, State: LiveStateNotFound}, LiveStateNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.live.EffectiveState(); got != tc.want {
				t.Fatalf("EffectiveState = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSkipReason_NamesTheRuntimeName(t *testing.T) {
	for _, st := range []LiveState{LiveStateJobExistsNotRead, LiveStateNotFound, LiveStateReadError} {
		if r := SkipReason(st, "acme-api-backend"); !strings.Contains(r, "acme-api-backend") {
			t.Errorf("reason for %q must name the runtime name, got %q", st, r)
		}
	}
	if r := SkipReason(LiveStateJobExistsNotRead, "x"); !strings.Contains(r, "job") {
		t.Errorf("job reason must say job, got %q", r)
	}
}

func TestReconcileGraphResult_SkipKeepsReason(t *testing.T) {
	var r ReconcileGraphResult
	r.Skip("api", "why")
	r.Skip("worker", "because")
	if len(r.Skipped) != 2 || r.Reasons["api"] != "why" || r.Reasons["worker"] != "because" {
		t.Fatalf("Skip must record service and reason: %+v", r)
	}
}

func TestAuditService_JobExistsNotRead(t *testing.T) {
	a := AuditService("api", nil, LiveServiceConfig{State: LiveStateJobExistsNotRead, RuntimeName: "acme-api-api"})
	if !hasGapContaining(a.Gaps, "not found") || !hasGapContaining(a.Gaps, "job") {
		t.Errorf("job state must give a not-found gap that names the job, got %v", a.Gaps)
	}
}

// JSON stays backward compatible: found and skipped stay; state, runtime_name
// and reasons are added.
func TestLiveJSON_BackwardCompatibleAndAdditive(t *testing.T) {
	live, _ := json.Marshal(LiveServiceConfig{Found: true, State: LiveStateRead, RuntimeName: "acme-api-api"})
	for _, key := range []string{`"found":true`, `"state":"read"`, `"runtime_name":"acme-api-api"`, `"startup_probe"`, `"liveness_probe"`} {
		if !strings.Contains(string(live), key) {
			t.Errorf("live JSON %s misses %s", live, key)
		}
	}
	var r ReconcileGraphResult
	r.Skip("api", "why")
	res, _ := json.Marshal(r)
	for _, key := range []string{`"skipped":["api"]`, `"reasons":{"api":"why"}`} {
		if !strings.Contains(string(res), key) {
			t.Errorf("result JSON %s misses %s", res, key)
		}
	}
}
