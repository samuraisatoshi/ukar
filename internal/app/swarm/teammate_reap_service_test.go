package swarmapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/envregistry"
)

// fakeKiller records every kill call instead of touching real OS processes.
type fakeKiller struct {
	tmuxKilled []string
	pidsKilled []int
	tmuxErr    error
	pidErr     map[int]error
}

func (f *fakeKiller) KillTmuxSession(_ context.Context, session string) error {
	f.tmuxKilled = append(f.tmuxKilled, session)
	return f.tmuxErr
}

func (f *fakeKiller) KillPID(_ context.Context, pid int) error {
	f.pidsKilled = append(f.pidsKilled, pid)
	if f.pidErr != nil {
		return f.pidErr[pid]
	}
	return nil
}

func TestReap_KillsTmuxAndEveryRegisteredPID(t *testing.T) {
	reg := envregistry.New(nil)
	reg.Record(envregistry.EnvRecord{
		EnvID: "claude-swarm-abc", Kind: envregistry.KindSwarmTeammate,
		Path: "111,222,333", OwnerKind: "swarm",
	})
	killer := &fakeKiller{}
	svc := NewTeammateReapService(reg, killer)

	reaped, err := svc.Reap(context.Background(), 0)
	if err != nil {
		t.Fatalf("Reap: %v", err)
	}
	if len(reaped) != 1 || reaped[0] != "claude-swarm-abc" {
		t.Fatalf("expected reaped=[claude-swarm-abc], got %v", reaped)
	}
	if len(killer.tmuxKilled) != 1 || killer.tmuxKilled[0] != "claude-swarm-abc" {
		t.Errorf("expected tmux session killed, got %v", killer.tmuxKilled)
	}
	if len(killer.pidsKilled) != 3 {
		t.Fatalf("expected all 3 registered PIDs killed, got %v", killer.pidsKilled)
	}
	for i, want := range []int{111, 222, 333} {
		if killer.pidsKilled[i] != want {
			t.Errorf("pid[%d] = %d, want %d", i, killer.pidsKilled[i], want)
		}
	}

	if got := reg.List(envregistry.Filter{Kind: envregistry.KindSwarmTeammate}); len(got) != 0 {
		t.Errorf("regression: registry row not forgotten after reap, got %+v", got)
	}
}

func TestReap_OnlyReapsRowsPastAgeThreshold(t *testing.T) {
	reg := envregistry.New(nil)
	reg.Record(envregistry.EnvRecord{EnvID: "fresh", Kind: envregistry.KindSwarmTeammate, Path: "1"})
	killer := &fakeKiller{}
	svc := NewTeammateReapService(reg, killer)

	reaped, err := svc.Reap(context.Background(), 24*time.Hour)
	if err != nil {
		t.Fatalf("Reap: %v", err)
	}
	if len(reaped) != 0 {
		t.Errorf("expected no reap for a fresh row under a 24h threshold, got %v", reaped)
	}
	if got := reg.List(envregistry.Filter{Kind: envregistry.KindSwarmTeammate}); len(got) != 1 {
		t.Errorf("fresh row should survive an age-gated reap, got %+v", got)
	}
}

func TestReap_IgnoresOtherKinds(t *testing.T) {
	reg := envregistry.New(nil)
	reg.Record(envregistry.EnvRecord{EnvID: "wt1", Kind: envregistry.KindWorktree})
	killer := &fakeKiller{}
	svc := NewTeammateReapService(reg, killer)

	reaped, err := svc.Reap(context.Background(), 0)
	if err != nil {
		t.Fatalf("Reap: %v", err)
	}
	if len(reaped) != 0 || len(killer.tmuxKilled) != 0 {
		t.Errorf("Reap must never touch non-swarm-teammate rows, reaped=%v killed=%v", reaped, killer.tmuxKilled)
	}
}

func TestReap_JoinsErrorsButContinuesOtherFleets(t *testing.T) {
	reg := envregistry.New(nil)
	reg.Record(envregistry.EnvRecord{EnvID: "bad", Kind: envregistry.KindSwarmTeammate, Path: "1"})
	reg.Record(envregistry.EnvRecord{EnvID: "good", Kind: envregistry.KindSwarmTeammate, Path: "2"})
	killer := &fakeKiller{tmuxErr: errors.New("tmux boom")}
	svc := NewTeammateReapService(reg, killer)

	reaped, err := svc.Reap(context.Background(), 0)
	if err == nil {
		t.Fatal("expected a joined error from the failing tmux kill")
	}
	if len(reaped) != 2 {
		t.Fatalf("a kill error on one fleet must not stop the other from being reaped, got %v", reaped)
	}
}
