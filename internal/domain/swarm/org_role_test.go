package swarm

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeOrgRole(t *testing.T) {
	cases := []struct {
		raw      string
		want     OrgRole
		wantErr  bool
		track    OrgTrack
		canLand  bool
		canEdit  bool
		perfGate bool
	}{
		{"", OrgRoleExecutor, false, TrackDelivery, false, true, false},
		{"backlog", OrgRoleBacklog, false, TrackStrategy, false, false, false},
		{"RESEARCH", OrgRoleResearch, false, TrackStrategy, false, false, false},
		{"formalizer", OrgRoleFormalizer, false, TrackStrategy, false, false, false},
		{"executor", OrgRoleExecutor, false, TrackDelivery, false, true, false},
		{"perf-demon", OrgRolePerfDemon, false, TrackDelivery, false, true, true},
		{"perf_demon", OrgRolePerfDemon, false, TrackDelivery, false, true, true},
		{"lander", OrgRoleLander, false, TrackDelivery, true, true, false},
		{"unknown", "", true, "", false, false, false},
	}
	for _, tc := range cases {
		got, err := NormalizeOrgRole(tc.raw)
		if tc.wantErr {
			if !errors.Is(err, ErrInvalidOrgRole) {
				t.Fatalf("NormalizeOrgRole(%q) err=%v, want ErrInvalidOrgRole", tc.raw, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("NormalizeOrgRole(%q) = (%q, %v), want %q", tc.raw, got, err, tc.want)
		}
		if got.Track() != tc.track || got.CanLandToMain() != tc.canLand || got.CanMutateCode() != tc.canEdit || got.RequiresMeasuredBenchmark() != tc.perfGate {
			t.Fatalf("role %q predicates mismatch: track=%q land=%v edit=%v perf=%v", got, got.Track(), got.CanLandToMain(), got.CanMutateCode(), got.RequiresMeasuredBenchmark())
		}
		if strings.TrimSpace(got.ContractGuidance()) == "" {
			t.Fatalf("role %q missing ContractGuidance", got)
		}
	}
}
