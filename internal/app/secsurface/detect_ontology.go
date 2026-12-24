package secsurfaceapp

// detect_ontology.go — the ontology_rule detector (CD-SECSURF-EVALUATOR). The answers come only from the
// stored ICG entity metadata; a missing answer is unknown, and relation answers are unknown in this card.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

type ontologyDetector struct {
	entities EntityLister
	rules    secsurface.RuleSet
	tbox     icg.TBox
}

func (d *ontologyDetector) Detect(ctx context.Context, t secsurface.Target, c secsurface.Check) secsurface.DetectorResult {
	if d.entities == nil {
		return secsurface.DetectorResult{Err: fmt.Errorf("ontology_rule %s: no entity lister", c.ID)}
	}
	ents, err := d.entities.Entities(ctx, t.Workspace)
	if err != nil {
		return secsurface.DetectorResult{Err: fmt.Errorf("ontology_rule %s: %w", c.ID, err)}
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].Env+"/"+ents[i].ID < ents[j].Env+"/"+ents[j].ID })
	var out []secsurface.Outcome
	var lines []string
	for _, e := range ents {
		a, err := answersOf(e)
		if err != nil {
			return secsurface.DetectorResult{Err: fmt.Errorf("ontology_rule %s: entity %s: %w", c.ID, e.ID, err)}
		}
		verdicts, unknown, err := d.rules.CheckVerdicts(e.TypeID, a)
		if err != nil {
			return secsurface.DetectorResult{Err: fmt.Errorf("ontology_rule %s: entity %s: %w", c.ID, e.ID, err)}
		}
		v, applies := verdicts[c.ID]
		if !applies {
			continue
		}
		o := secsurface.Outcome{Subject: e.Env + "/" + e.ID, Verdict: v}
		if _, ok := d.tbox.ProviderOf(e.TypeID); !ok {
			o.Verdict = secsurface.VerdictNeedsEvidence
			o.Evidence = append(o.Evidence, "no_tree: type "+e.TypeID+" has no provider tree")
		}
		for _, k := range unknown {
			o.Evidence = append(o.Evidence, "unknown: "+k)
		}
		out = append(out, o)
		lines = append(lines, fmt.Sprintf("%s|%s|%v", o.Subject, e.TypeID, a))
	}
	return secsurface.DetectorResult{Outcomes: out, Digest: digestOf(lines)}
}

// answersOf reads the fact answers from the top-level metadata keys: a string, or a boolean as
// "true"/"false". Any other JSON type is kept as an invalid value, so a question that asks it fails.
func answersOf(e icg.Entity) (secsurface.Answers, error) {
	a := secsurface.Answers{}
	if len(e.Metadata) == 0 || string(e.Metadata) == "null" {
		return a, nil
	}
	var m map[string]any
	if err := json.Unmarshal(e.Metadata, &m); err != nil {
		return nil, fmt.Errorf("metadata is not a JSON object: %w", err)
	}
	for k, v := range m {
		switch x := v.(type) {
		case string:
			a[secsurface.QuestionKey(secsurface.PredFact, k)] = x
		case bool:
			a[secsurface.QuestionKey(secsurface.PredFact, k)] = fmt.Sprint(x)
		default:
			a[secsurface.QuestionKey(secsurface.PredFact, k)] = fmt.Sprintf("<invalid %T>", v)
		}
	}
	return a, nil
}
