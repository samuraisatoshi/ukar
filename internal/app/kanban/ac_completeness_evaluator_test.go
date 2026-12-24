package kbapp_test

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
)

func makeProfile(concurrency, stateMachine, distribution, security, dataIntegrity, algorithmic kanban.DimensionLevel) kanban.ComplexityProfile {
	return kanban.ComplexityProfile{
		Concurrency:   concurrency,
		StateMachine:  stateMachine,
		Distribution:  distribution,
		Security:      security,
		DataIntegrity: dataIntegrity,
		Algorithmic:   algorithmic,
	}
}

func makeCard(criteria ...string) kanban.Card {
	c := kanban.Card{ID: "CD-TEST", Title: "test"}
	for _, desc := range criteria {
		c.Criteria = append(c.Criteria, kanban.Criterion{Description: desc})
	}
	return c
}

func TestAcEvaluator_HighProfile_RequiresFive(t *testing.T) {
	t.Parallel()
	ev := kbapp.NewAcCompletenessEvaluator()
	profile := makeProfile(kanban.DimensionHigh, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone)
	card := makeCard("AC1: specific thing", "AC2: another thing", "AC3: more", "AC4: and more", "AC5: last one")

	result := ev.Evaluate(card, profile)

	if result.MinRequired != 5 {
		t.Errorf("MinRequired = %d, want 5", result.MinRequired)
	}
	if !result.Passed {
		t.Errorf("Passed = false, want true for 5 good ACs with high profile")
	}
}

func TestAcEvaluator_MediumProfile_RequiresThree(t *testing.T) {
	t.Parallel()
	ev := kbapp.NewAcCompletenessEvaluator()
	profile := makeProfile(kanban.DimensionNone, kanban.DimensionMedium, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone)
	card := makeCard("AC1: specific thing", "AC2: another", "AC3: one more")

	result := ev.Evaluate(card, profile)

	if result.MinRequired != 3 {
		t.Errorf("MinRequired = %d, want 3", result.MinRequired)
	}
	if !result.Passed {
		t.Errorf("Passed = false, want true for 3 good ACs with medium profile")
	}
}

// TestAcEvaluator_LowProfile_RequiresFloor: low/none profiles fall back to the
// constant floor MinCriteriaFloor (2), decoupled from the volatile profile (CD-770).
func TestAcEvaluator_LowProfile_RequiresFloor(t *testing.T) {
	t.Parallel()
	ev := kbapp.NewAcCompletenessEvaluator()
	profile := makeProfile(kanban.DimensionLow, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone)
	card := makeCard("AC1: specific and clear", "AC2: another specific one")

	result := ev.Evaluate(card, profile)

	if result.MinRequired != kanban.MinCriteriaFloor {
		t.Errorf("MinRequired = %d, want %d (floor)", result.MinRequired, kanban.MinCriteriaFloor)
	}
	if !result.Passed {
		t.Errorf("Passed = false, want true for 2 good ACs at the floor")
	}
}

// TestAcEvaluator_NoneProfile_FloorBlocksSingleAC: an empty profile still
// enforces the floor of 2, so a single AC fails (CD-770 AC-floor).
func TestAcEvaluator_NoneProfile_FloorBlocksSingleAC(t *testing.T) {
	t.Parallel()
	ev := kbapp.NewAcCompletenessEvaluator()
	profile := makeProfile(kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone)
	card := makeCard("AC1: the only criterion")

	result := ev.Evaluate(card, profile)

	if result.MinRequired != kanban.MinCriteriaFloor {
		t.Errorf("MinRequired = %d, want %d (floor)", result.MinRequired, kanban.MinCriteriaFloor)
	}
	if result.Passed {
		t.Error("Passed = true, want false: 1 AC is below the floor of 2")
	}
}


func TestAcEvaluator_VagueAC_DetectedAndFails(t *testing.T) {
	t.Parallel()
	ev := kbapp.NewAcCompletenessEvaluator()
	profile := makeProfile(kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone)
	card := makeCard("build passa sem erros")

	result := ev.Evaluate(card, profile)

	if len(result.Issues) == 0 {
		t.Error("want issues for vague AC, got none")
	}
	if result.Passed {
		t.Error("Passed = true, want false for vague AC (score=0)")
	}
}

func TestAcEvaluator_InsufficientCount_Fails(t *testing.T) {
	t.Parallel()
	ev := kbapp.NewAcCompletenessEvaluator()
	profile := makeProfile(kanban.DimensionHigh, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone)
	card := makeCard("AC1: good criterion", "AC2: another good one")

	result := ev.Evaluate(card, profile)

	if result.Passed {
		t.Error("Passed = true, want false: only 2 of 5 required ACs")
	}
	if result.MinRequired != 5 {
		t.Errorf("MinRequired = %d, want 5", result.MinRequired)
	}
}

func TestAcEvaluator_ScoreCappedAtOne(t *testing.T) {
	t.Parallel()
	ev := kbapp.NewAcCompletenessEvaluator()
	profile := makeProfile(kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone, kanban.DimensionNone)
	card := makeCard("AC1: good", "AC2: also good", "AC3: and this too")

	result := ev.Evaluate(card, profile)

	if result.Score > 1.0 {
		t.Errorf("Score = %f, want <= 1.0", result.Score)
	}
}
