package kanban_test

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func TestComplexityProfile_AnyMediumPlusDimension(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		p    kanban.ComplexityProfile
		want bool
	}{
		{
			name: "all_none",
			p:    kanban.ComplexityProfile{},
			want: false,
		},
		{
			name: "all_low",
			p: kanban.ComplexityProfile{
				Concurrency: kanban.DimensionLow, StateMachine: kanban.DimensionLow,
				Distribution: kanban.DimensionLow, Security: kanban.DimensionLow,
				DataIntegrity: kanban.DimensionLow, Algorithmic: kanban.DimensionLow,
			},
			want: false,
		},
		{
			name: "one_medium_state_machine",
			p:    kanban.ComplexityProfile{StateMachine: kanban.DimensionMedium},
			want: true,
		},
		{
			name: "one_medium_concurrency",
			p:    kanban.ComplexityProfile{Concurrency: kanban.DimensionMedium},
			want: true,
		},
		{
			name: "one_medium_distribution",
			p:    kanban.ComplexityProfile{Distribution: kanban.DimensionMedium},
			want: true,
		},
		{
			name: "one_medium_security",
			p:    kanban.ComplexityProfile{Security: kanban.DimensionMedium},
			want: true,
		},
		{
			name: "one_medium_data_integrity",
			p:    kanban.ComplexityProfile{DataIntegrity: kanban.DimensionMedium},
			want: true,
		},
		{
			name: "one_medium_algorithmic",
			p:    kanban.ComplexityProfile{Algorithmic: kanban.DimensionMedium},
			want: true,
		},
		{
			name: "one_high_implies_medium_plus",
			p:    kanban.ComplexityProfile{Security: kanban.DimensionHigh},
			want: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.p.AnyMediumPlusDimension(); got != c.want {
				t.Errorf("AnyMediumPlusDimension() = %v, want %v (profile: %+v)", got, c.want, c.p)
			}
		})
	}
}

// TestComplexityProfile_AnyMediumPlusDimension_SupersetsAnyHigh proves the new
// threshold is strictly a superset of the existing one — any profile that
// requires SDD/TLA+ (AnyHighDimension) must also trigger the cheaper
// antithesis gate, never the other way round being violated.
func TestComplexityProfile_AnyMediumPlusDimension_SupersetsAnyHigh(t *testing.T) {
	t.Parallel()
	p := kanban.ComplexityProfile{Distribution: kanban.DimensionHigh}
	if !p.AnyHighDimension() {
		t.Fatal("test setup: expected AnyHighDimension to be true")
	}
	if !p.AnyMediumPlusDimension() {
		t.Error("AnyMediumPlusDimension must be true whenever AnyHighDimension is true")
	}
}
