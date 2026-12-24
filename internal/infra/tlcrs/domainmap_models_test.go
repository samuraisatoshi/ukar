package tlcrs

import "testing"

// domainMapModel is one cfg of the CD-DOMAINMAP-INVARIANTS models and the verdict it must give.
type domainMapModel struct {
	id   string
	exit int
	name string // the invariant that the dev cfg breaks; empty for the design cfg
}

// The design cfgs must pass. Each dev cfg must break the invariant of a known store or traversal fault.
var domainMapModels = []domainMapModel{
	{id: "DMSYNC-fixed", exit: 0},
	{id: "DMSYNC-m1", exit: 12, name: "FaithfulEntities"},
	{id: "DMSYNC-m2", exit: 12, name: "FaithfulRelations"},
	{id: "DMSYNC-m3", exit: 12, name: "NoDanglingCallee"},
	{id: "DMBLAST-fixed", exit: 0},
	{id: "DMBLAST-m1", exit: 12, name: "SeedNotInOwnRadius"},
	{id: "DMBLAST-m2", exit: 12, name: "RowsBoundedByNodes"},
	{id: "DMBLAST-m3", exit: 12, name: "OneExpansionPerNode"},
}

func domainMapCases(t *testing.T) map[string]goldenCase {
	t.Helper()
	byID := map[string]goldenCase{}
	for _, c := range loadGolden(t) {
		byID[c.ID] = c
	}
	return byID
}

// TestDomainMapModels_GoldenKeepsTheVerdicts needs no engine. A new golden run cannot change a verdict in silence.
// TestParity_RepoSpecsMatchTheJavaGolden runs these cases on tlc-rs and checks the exit, the name and the counts.
func TestDomainMapModels_GoldenKeepsTheVerdicts(t *testing.T) {
	byID := domainMapCases(t)
	for _, m := range domainMapModels {
		c, ok := byID[m.id]
		if !ok {
			t.Errorf("%s: no golden case", m.id)
			continue
		}
		if c.Exit != m.exit || c.Name != m.name || c.Heavy {
			t.Errorf("%s: golden exit %d name %q heavy %v, want exit %d name %q heavy false", m.id, c.Exit, c.Name, c.Heavy, m.exit, m.name)
		}
	}
}
