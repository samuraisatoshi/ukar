
package vaultops

import (
	"context"
	"reflect"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type fakeCardReader struct {
	cards map[string]kanban.Card
}

func (f fakeCardReader) GetCard(_ context.Context, id string) (kanban.Card, error) {
	c, ok := f.cards[id]
	if !ok {
		return kanban.Card{}, kanban.ErrNotFound
	}
	return c, nil
}

// mixedScopeDoc is a realistic scope-doc fixture combining every content kind
// the S1 engine must tell apart: checkbox mirrors of the card's own
// acceptance criteria, a checkbox mirror by bare ID token, a GENUINE
// checklist (must never be proposed), duplicated Title/Description/Status,
// and narrative Decisão/Riscos sections (must never be proposed, even though
// one deliberately restates a criterion verbatim to prove the narrative gate
// wins over an otherwise-qualifying match).
const mixedScopeDoc = `---
card: CD-999
---

# CD-999 — Compressão de scope docs do vault

## Descrição

Implementar engine determinístico que remove conteúdo espelhado do board nos scope docs do vault, comparando checkboxes e descrição contra os dados do card no Postgres.

## Critérios de Aceite

- [ ] Detector de checkbox distingue espelho de board de checklist genuíno
- [ ] Diff de AC/title/status usa ports existentes do domínio kanban
- [ ] Zero uso de LLM, determinístico

## Checklist de Implementação

- [ ] Configurar ambiente de desenvolvimento local
- [x] Revisar PR com o time antes de mergear
- [ ] Depende de CT-COMPRESS-2 para expor o endpoint HTTP

## Decisão

Optamos por não reutilizar o parser interno do FilesystemVaultRepository porque é infra e o app não deve depender de infra; escrevemos um parser de heading próprio e simples.

## Riscos

Se o threshold de containment for baixo demais, o motor pode propor remoção de texto que não é realmente um espelho.

- [ ] Zero uso de LLM, determinístico

## Status

Status: doing
`

func fixtureCard() kanban.Card {
	return kanban.Card{
		ID:          "CD-999",
		Title:       "Compressão de scope docs do vault",
		Description: "Implementar engine determinístico que remove conteúdo espelhado do board nos scope docs do vault, comparando checkboxes e descrição contra os dados do card no Postgres.",
		Status:      kanban.StatusDoing,
		Criteria: []kanban.Criterion{
			{Description: "Detector de checkbox distingue espelho de board de checklist genuíno"},
			{Description: "Diff de AC/title/status usa ports existentes do domínio kanban"},
			{Description: "Zero uso de LLM, determinístico"},
		},
	}
}

func TestEngineAnalyze_MixedScopeDoc(t *testing.T) {
	card := fixtureCard()
	eng := NewEngine(fakeCardReader{cards: map[string]kanban.Card{card.ID: card}})

	proposal, err := eng.Analyze(context.Background(), "12-Scope-Docs/CD-999-scope.md", mixedScopeDoc)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if proposal.CardID != "CD-999" {
		t.Fatalf("CardID = %q, want CD-999", proposal.CardID)
	}

	byReason := map[Reason]int{}
	texts := map[string]bool{}
	for _, item := range proposal.Items {
		byReason[item.Reason]++
		texts[item.Text] = true
	}

	// AC1: exactly the 3 criteria-mirroring checkboxes + the 1 bare-ID-token
	// checkbox are proposed as mirror-checkbox — never the 2 genuine checklist
	// items, and never the criterion restated inside the narrative "Riscos"
	// section.
	if got := byReason[ReasonMirrorCheckbox]; got != 4 {
		t.Errorf("mirror-checkbox items = %d, want 4 (items: %+v)", got, proposal.Items)
	}
	for _, genuine := range []string{
		"Configurar ambiente de desenvolvimento local",
		"Revisar PR com o time antes de mergear",
	} {
		for _, item := range proposal.Items {
			if item.Text == "- [ ] "+genuine || item.Text == "- [x] "+genuine {
				t.Errorf("genuine checklist item wrongly proposed: %q", item.Text)
			}
		}
	}

	// AC2: Description, Title (heading), and Status are each flagged once as
	// duplicate-description.
	if got := byReason[ReasonDuplicateDescription]; got != 3 {
		t.Errorf("duplicate-description items = %d, want 3 (items: %+v)", got, proposal.Items)
	}

	// AC5: narrative sections (Decisão, Riscos) never contribute items, even
	// though Riscos contains a checkbox that verbatim-restates a criterion.
	for _, item := range proposal.Items {
		if item.Heading == "Decisão" || item.Heading == "Riscos" {
			t.Errorf("narrative section %q leaked into proposal: %+v", item.Heading, item)
		}
	}

	wantTotal := 7
	if len(proposal.Items) != wantTotal {
		t.Errorf("total items = %d, want %d: %+v", len(proposal.Items), wantTotal, proposal.Items)
	}
}

func TestEngineAnalyze_Deterministic(t *testing.T) {
	card := fixtureCard()
	eng := NewEngine(fakeCardReader{cards: map[string]kanban.Card{card.ID: card}})

	first, err := eng.Analyze(context.Background(), "12-Scope-Docs/CD-999-scope.md", mixedScopeDoc)
	if err != nil {
		t.Fatalf("Analyze (1st run): %v", err)
	}
	second, err := eng.Analyze(context.Background(), "12-Scope-Docs/CD-999-scope.md", mixedScopeDoc)
	if err != nil {
		t.Fatalf("Analyze (2nd run): %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("Analyze is not deterministic:\nfirst:  %+v\nsecond: %+v", first, second)
	}
}

func TestEngineAnalyze_NoCardAssociation(t *testing.T) {
	eng := NewEngine(fakeCardReader{cards: map[string]kanban.Card{}})

	proposal, err := eng.Analyze(context.Background(), "12-Kb/general-note.md", "# Just a note\n\nNo card here.\n")
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if proposal.CardID != "" || len(proposal.Items) != 0 {
		t.Fatalf("expected empty proposal for a non-card doc, got %+v", proposal)
	}
}

func TestEngineAnalyze_UnknownCardIsError(t *testing.T) {
	eng := NewEngine(fakeCardReader{cards: map[string]kanban.Card{}})

	_, err := eng.Analyze(context.Background(), "12-Scope-Docs/CD-999-scope.md", mixedScopeDoc)
	if err == nil {
		t.Fatal("expected an error for an unresolvable card ID, got nil")
	}
}

func TestDeriveCardID(t *testing.T) {
	tests := []struct {
		name, path, text, want string
	}{
		{"frontmatter wins", "notes/foo.md", "---\ncard: CD-042\n---\nbody", "CD-042"},
		{"filename fallback", "12-Scope-Docs/CD-123-scope.md", "no frontmatter here", "CD-123"},
		{"task id in filename", "CT-COMPRESS-1-scope.md", "body", "CT-COMPRESS-1"},
		{"no id anywhere", "kb/general.md", "nothing to see", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DeriveCardID(tt.path, tt.text); got != tt.want {
				t.Errorf("DeriveCardID(%q, ...) = %q, want %q", tt.path, got, tt.want)
			}
		})
	}
}

