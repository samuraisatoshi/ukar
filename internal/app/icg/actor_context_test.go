package icgapp_test

import (
	"context"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
)

func TestActorFromContext(t *testing.T) {
	if got := icgapp.ActorFromContext(context.Background()); got != "" {
		t.Errorf("a context with no actor gave %q, want an empty actor", got)
	}
	if got := icgapp.ActorFromContext(icgapp.ContextWithActor(context.Background(), "sess-1")); got != "sess-1" {
		t.Errorf("actor = %q, want sess-1", got)
	}
	if got := icgapp.ActorFromContext(icgapp.ContextWithActor(context.Background(), "")); got != "" {
		t.Errorf("an empty actor must stay empty, got %q", got)
	}
}
