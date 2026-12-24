package kanban

// GroomingProfileMetaKey is the card metadata key where the full grooming
// validation result is stored (complexity_profile + ac_completeness).
const GroomingProfileMetaKey = "grooming_profile"

// AcCompletenessResult is the output of the AC quality gate during grooming.
// Score is the fraction of non-vague ACs over MinRequired (capped at 1.0).
// Passed is true when Score >= 0.6 and len(Criteria) >= MinRequired.
type AcCompletenessResult struct {
	Score       float32  `json:"score"`
	Issues      []string `json:"issues"`
	MinRequired int      `json:"min_required"`
	Passed      bool     `json:"passed"`
}

// MinCriteriaFloor is the minimum number of acceptance criteria every card must
// have regardless of its complexity profile. Decoupling the floor from the
// (volatile) profile keeps the AC gate deterministic: a card always needs at
// least this many ACs; the profile only raises the bar above the floor (CD-770).
const MinCriteriaFloor = 2

// MinRequiredACs returns the minimum number of acceptance criteria expected
// for a card based on the highest-risk dimension in its ComplexityProfile.
// high → 5, medium → 3, otherwise the constant MinCriteriaFloor. The low/none
// case is pinned to the floor rather than derived from the profile so a card's
// AC bar does not drift with non-deterministic classification (CD-770).
func MinRequiredACs(profile ComplexityProfile) int {
	if profile.AnyHighDimension() {
		return 5
	}
	if profile.AnyMediumDimension() {
		return 3
	}
	return MinCriteriaFloor
}

// DeterministicACProfile returns the complexity profile that drives the AC bar
// deterministically (EP-078 W3): an empty profile (min_required = MinCriteriaFloor)
// unless the state space is non-deterministic, in which case the bar is bumped
// one tier (Medium → min_required 3). The acceptance-criteria gate therefore no
// longer depends on the volatile LLM complexity profile — only on the
// deterministic signal derived from the card + cardtasks (CD-773).
func DeterministicACProfile(nonDeterministicStateSpace bool) ComplexityProfile {
	if nonDeterministicStateSpace {
		return ComplexityProfile{StateMachine: DimensionMedium}
	}
	return ComplexityProfile{}
}

// AnyMediumDimension returns true when at least one dimension is rated Medium.
func (p ComplexityProfile) AnyMediumDimension() bool {
	return p.Concurrency == DimensionMedium ||
		p.StateMachine == DimensionMedium ||
		p.Distribution == DimensionMedium ||
		p.Security == DimensionMedium ||
		p.DataIntegrity == DimensionMedium ||
		p.Algorithmic == DimensionMedium
}

var vaguePatterns = []string{
	"build passa",
	"build pass",
	"funciona corretamente",
	"works correctly",
	"sem erros",
	"no errors",
	"deve funcionar",
	"should work",
	"não quebra",
	"doesn't break",
	"does not break",
	"tudo ok",
	"everything ok",
	"all good",
}

// VaguePatterns returns the list of lower-cased substrings that indicate a vague AC.
func VaguePatterns() []string { return vaguePatterns }
