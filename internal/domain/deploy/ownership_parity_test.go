package deploy

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

func mOwn(service, env, owner string, consumers []string, keys ...string) Manifest {
	evs := make([]EnvVar, len(keys))
	for i, k := range keys {
		evs[i] = EnvVar{Key: k}
	}
	return Manifest{Service: service, Env: Env(env), EnvVars: evs,
		Ownership: shared.Ownership{OwnerWorkspaceID: owner, Consumers: consumers}}
}

func TestCheckOwnershipParity_Collision(t *testing.T) {
	rep := CheckOwnershipParity([]Manifest{
		mOwn("api", "dev", "COMP-A", nil),
		mOwn("api", "prod", "COMP-B", nil), // same service, different owner
	})
	if rep.Ok {
		t.Fatal("must flag ownership collision")
	}
	found := false
	for _, is := range rep.Issues {
		if is.Kind == "ownership-collision" && is.Service == "api" {
			found = true
			if len(is.Owners) != 2 {
				t.Fatalf("collision must list both owners; got %v", is.Owners)
			}
		}
	}
	if !found {
		t.Fatalf("no collision issue: %+v", rep.Issues)
	}
}

func TestCheckOwnershipParity_ConsumerDrift(t *testing.T) {
	rep := CheckOwnershipParity([]Manifest{
		mOwn("web", "dev", "COMP-A", []string{"COMP-B"}, "API_URL", "TOKEN"),
		mOwn("web", "prod", "COMP-A", []string{"COMP-B"}, "API_URL"), // prod missing TOKEN → drift
	})
	if rep.Ok {
		t.Fatal("must flag consumer drift")
	}
	found := false
	for _, is := range rep.Issues {
		if is.Kind == "consumer-drift" && is.Service == "web" {
			found = true
			if len(is.Consumers) != 1 || is.Consumers[0] != "COMP-B" {
				t.Fatalf("drift must name affected consumers; got %v", is.Consumers)
			}
		}
	}
	if !found {
		t.Fatalf("no consumer-drift issue: %+v", rep.Issues)
	}
}

func TestCheckOwnershipParity_Clean(t *testing.T) {
	rep := CheckOwnershipParity([]Manifest{
		mOwn("api", "dev", "COMP-A", []string{"COMP-B"}, "K"),
		mOwn("api", "prod", "COMP-A", []string{"COMP-B"}, "K"),
	})
	if !rep.Ok || len(rep.Issues) != 0 {
		t.Fatalf("clean config must have no issues; got %+v", rep.Issues)
	}
}
