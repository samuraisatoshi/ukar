package workspace_test

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

func TestCardPolicySource_Of(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	gives := func(p workspace.CardPolicy) workspace.CardPolicySource {
		return func(context.Context, string) workspace.CardPolicy { return p }
	}
	cases := []struct {
		name string
		src  workspace.CardPolicySource
		want workspace.CardPolicy
	}{
		{"a nil source", nil, workspace.CardPolicyV1},
		{"v1", gives(workspace.CardPolicyV1), workspace.CardPolicyV1},
		{"v2", gives(workspace.CardPolicyV2), workspace.CardPolicyV2},
		{"an empty value", gives(""), workspace.CardPolicyV1},
		{"upper case V2", gives("V2"), workspace.CardPolicyV1},
		{"a later version", gives("v3"), workspace.CardPolicyV1},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.src.Of(ctx, "WS-1"); got != tc.want {
				t.Fatalf("Of = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCardPolicySource_OfPassesTheWorkspaceID(t *testing.T) {
	t.Parallel()
	var seen string
	src := workspace.CardPolicySource(func(_ context.Context, id string) workspace.CardPolicy {
		seen = id
		return workspace.CardPolicyV2
	})
	_ = src.Of(context.Background(), "WS-SEEN")
	if seen != "WS-SEEN" {
		t.Fatalf("the source got %q, want WS-SEEN", seen)
	}
}
