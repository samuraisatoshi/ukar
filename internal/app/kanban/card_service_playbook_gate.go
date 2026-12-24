package kbapp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// checkPlaybookReviewGate enforces INV-PLAYBOOK-NO-SILENT-SKIP and
// INV-MEASURED-PROOF-ONLY when a card opts in via playbook_dispositions or
// playbook_strict="true" metadata (CD-SWARM-05).
func (s *CardService) checkPlaybookReviewGate(c kanban.Card) error {
	if c.Metadata == nil {
		return nil
	}
	rawDisp := strings.TrimSpace(c.Metadata["playbook_dispositions"])
	strict := strings.EqualFold(strings.TrimSpace(c.Metadata["playbook_strict"]), "true")
	if rawDisp == "" && !strict {
		return nil
	}
	var disps []kanban.StepDisposition
	if rawDisp != "" {
		if err := json.Unmarshal([]byte(rawDisp), &disps); err != nil {
			return fmt.Errorf("%w: invalid playbook_dispositions JSON: %v", kanban.ErrInvalidTransition, err)
		}
	}
	var citations []kanban.PrincipleCitation
	if rawCit := strings.TrimSpace(c.Metadata["principle_citations"]); rawCit != "" {
		if err := json.Unmarshal([]byte(rawCit), &citations); err != nil {
			return fmt.Errorf("%w: invalid principle_citations JSON: %v", kanban.ErrInvalidTransition, err)
		}
	}
	wt := kanban.ClassifyWorkType(c)
	if violations := kanban.ValidateReviewReadiness(wt, disps, citations); len(violations) > 0 {
		return fmt.Errorf("%w: playbook review gate failed: %s", kanban.ErrInvalidTransition, strings.Join(violations, "; "))
	}
	return nil
}
