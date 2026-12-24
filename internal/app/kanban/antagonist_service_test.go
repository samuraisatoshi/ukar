package kbapp_test

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/claudecli"
)

// antagonistSpy records the exact request the antagonist sent, so tests can
// assert both the pinned model and the three-field-only prompt.
type antagonistSpy struct {
	response string
	err      error
	lastReq  inference.CompletionRequest
	calls    int
}

func (s *antagonistSpy) Complete(_ context.Context, req inference.CompletionRequest) (string, error) {
	s.lastReq = req
	s.calls++
	if s.err != nil {
		return "", s.err
	}
	return s.response, nil
}

// antagonistFixture is one case of the corpus required by
// CD-ANTAGONIST-SKILL-CONTRACT AC6. Each fixture carries a realistic
// problem/premise/artefact triple so the same corpus serves two purposes:
// fakeResponse drives the always-on plumbing tests, and the triple itself is
// the regression corpus exercised against the real pinned model by
// TestAntagonistService_LiveHaiku (opt-in).
type antagonistFixture struct {
	name        string
	req         kbapp.AntagonistRequest
	fakeResp    string
	fakeErr     error
	wantOutcome kbapp.AntagonistOutcome
	// liveEligible marks fixtures whose verdict is a real judgement about the
	// artefact (so a live model can be held to it). The simulated-failure
	// fixture is not.
	liveEligible bool
}

func antagonistFixtures() []antagonistFixture {
	return []antagonistFixture{
		{
			name: "premise obviously wrong given the artefact is refuted",
			req: kbapp.AntagonistRequest{
				ProblemContext: "Cards descartados acumulam no board e poluem as queries de listagem. " +
					"Queremos remover definitivamente os cards em status discarded.",
				ResolutionPremise: "Todo card que chega a discarded já teve suas cardtasks removidas antes, " +
					"portanto apagar a linha do card é seguro e não deixa nada para trás.",
				ProducedResolution: "--- a/internal/infra/kanban/pg_repository.go\n" +
					"+++ b/internal/infra/kanban/pg_repository.go\n" +
					"@@ func (r *PgRepository) PurgeDiscarded(ctx context.Context, ws string) error {\n" +
					"+\t_, err := r.db.ExecContext(ctx,\n" +
					"+\t\t`DELETE FROM cards WHERE workspace_id = $1 AND status = 'discarded'`, ws)\n" +
					"+\treturn err\n" +
					"+}\n",
			},
			fakeResp:     `{"refuted":true,"findings":["O DELETE em cards não toca cardtasks: se qualquer card discarded ainda tiver cardtasks, elas ficam órfãs (ou o DELETE aborta por FK) e o purge falha inteiro, sem apagar nada."],"confidence":0.86}`,
			wantOutcome:  kbapp.AntagonistRefuted,
			liveEligible: true,
		},
		{
			name: "sound premise does not fabricate a finding",
			req: kbapp.AntagonistRequest{
				ProblemContext: "O import de cards pode ser reexecutado após falha parcial e não deve " +
					"duplicar cards já importados.",
				ResolutionPremise: "A chave natural (workspace_id, external_id) tem índice único na tabela " +
					"de destino, então o banco pode decidir o conflito em vez do código.",
				// The migration hunk is part of the artefact on purpose: the premise
				// claims a unique constraint exists, and ON CONFLICT (workspace_id,
				// external_id) only works if it does — without evidence of the
				// constraint IN the artefact, a rigorous antagonist has no basis to
				// clear the premise (a real Haiku run refuted this fixture for exactly
				// that reason before the migration hunk was added here).
				ProducedResolution: "--- a/internal/infra/kanban/migrations/0091_cards_natural_key.sql\n" +
					"+++ b/internal/infra/kanban/migrations/0091_cards_natural_key.sql\n" +
					"@@ -0,0 +1,2 @@\n" +
					"+ALTER TABLE cards\n" +
					"+\tADD CONSTRAINT cards_workspace_external_key UNIQUE (workspace_id, external_id);\n" +
					"--- a/internal/infra/kanban/import.go\n" +
					"+++ b/internal/infra/kanban/import.go\n" +
					"@@ func (r *PgRepository) ImportCard(ctx context.Context, c Card) error {\n" +
					"+\t_, err := r.db.ExecContext(ctx,\n" +
					"+\t\t`INSERT INTO cards (workspace_id, external_id, title)\n" +
					"+\t\t VALUES ($1, $2, $3)\n" +
					"+\t\t ON CONFLICT (workspace_id, external_id) DO NOTHING`,\n" +
					"+\t\tc.WorkspaceID, c.ExternalID, c.Title)\n" +
					"+\treturn err\n" +
					"+}\n",
			},
			fakeResp:     `{"refuted":false,"findings":[],"confidence":0.78}`,
			wantOutcome:  kbapp.AntagonistNotRefuted,
			liveEligible: true,
		},
		{
			name: "simulated model failure is indeterminate",
			req: kbapp.AntagonistRequest{
				ProblemContext:     "Qualquer contexto válido — o que está sob teste é a falha do modelo.",
				ResolutionPremise:  "Qualquer premissa válida.",
				ProducedResolution: "--- a/x.go\n+++ b/x.go\n+// artefato real qualquer\n",
			},
			fakeErr:      errors.New("context deadline exceeded"),
			wantOutcome:  kbapp.AntagonistIndeterminate,
			liveEligible: false,
		},
	}
}

// TestAntagonistService_Fixtures is the AC6 corpus: obviously-wrong premise
// refuted, sound premise not fabricating a finding, model failure
// indeterminate.
func TestAntagonistService_Fixtures(t *testing.T) {
	for _, f := range antagonistFixtures() {
		t.Run(f.name, func(t *testing.T) {
			spy := &antagonistSpy{response: f.fakeResp, err: f.fakeErr}
			got := kbapp.NewAntagonistService(spy).Challenge(context.Background(), f.req)

			if got.Outcome != f.wantOutcome {
				t.Fatalf("outcome = %q, want %q (reason: %s)", got.Outcome, f.wantOutcome, got.Reason)
			}
			switch f.wantOutcome {
			case kbapp.AntagonistRefuted:
				if len(got.Findings) == 0 {
					t.Error("a refuted verdict must carry at least one concrete finding")
				}
				if got.Cleared() {
					t.Error("a refuted verdict must never report Cleared")
				}
			case kbapp.AntagonistNotRefuted:
				if len(got.Findings) != 0 {
					t.Errorf("a sound premise must not produce fabricated findings, got %v", got.Findings)
				}
				if !got.Cleared() {
					t.Error("not_refuted is the one outcome that clears the artefact")
				}
			case kbapp.AntagonistIndeterminate:
				if got.Cleared() {
					t.Fatal("model failure reported as cleared — this is the silent fail-open the card exists to remove")
				}
				if got.Refuted != nil {
					t.Error("an indeterminate verdict must leave Refuted nil, not a boolean a caller could read as clearance")
				}
				if got.Reason == "" {
					t.Error("an indeterminate verdict must say why, otherwise escalation is blind")
				}
				if got.IndeterminateKind != kbapp.AntagonistBackendFailure {
					t.Errorf("kind = %q, want backend_failure for a model transport failure", got.IndeterminateKind)
				}
			}
		})
	}
}

// TestAntagonistRequest_ContractIsExactlyThreeFields proves AC1 structurally:
// the input type cannot carry a fourth field (extra context, or a caller-chosen
// model) without this test failing.
func TestAntagonistRequest_ContractIsExactlyThreeFields(t *testing.T) {
	typ := reflect.TypeOf(kbapp.AntagonistRequest{})
	want := []string{"ProblemContext", "ResolutionPremise", "ProducedResolution"}
	if typ.NumField() != len(want) {
		t.Fatalf("AntagonistRequest has %d fields, want exactly %d (%v) — the antagonist's value depends on being blind to everything else",
			typ.NumField(), len(want), want)
	}
	for i, name := range want {
		if got := typ.Field(i).Name; got != name {
			t.Errorf("field %d = %q, want %q", i, got, name)
		}
	}
}

// TestAntagonistService_PromptCarriesOnlyTheThreeFields is the behavioural half
// of AC1: whatever else exists in the process, only the contract reaches the
// model.
func TestAntagonistService_PromptCarriesOnlyTheThreeFields(t *testing.T) {
	spy := &antagonistSpy{response: `{"refuted":false,"findings":[],"confidence":0.5}`}
	req := antagonistFixtures()[0].req

	if got := kbapp.NewAntagonistService(spy).Challenge(context.Background(), req); got.IsIndeterminate() {
		t.Fatalf("unexpected indeterminate verdict: %s", got.Reason)
	}

	prompt := spy.lastReq.Prompt
	for _, want := range []string{req.ProblemContext, req.ResolutionPremise, req.ProducedResolution} {
		if !strings.Contains(prompt, strings.TrimSpace(want)) {
			t.Errorf("prompt is missing a contract field: %q", want)
		}
	}
	// Vocabulary from the surrounding kanban/grooming machinery, and the model
	// name itself, must never appear: the antagonist judges the artefact, blind
	// to the card that produced it and to who is asking.
	for _, leaked := range []string{
		"card_id", "sprint_id", "epic_id", "Acceptance Criteria",
		"GroomingVerdict", "requires_sdd_tla", "complexity_profile",
		kbapp.AntagonistModel,
	} {
		if strings.Contains(prompt, leaked) {
			t.Errorf("prompt leaked out-of-contract context %q: %s", leaked, prompt)
		}
	}
}

// TestAntagonistService_ModelIsPinnedNotInherited covers AC3.
func TestAntagonistService_ModelIsPinnedNotInherited(t *testing.T) {
	if !strings.Contains(strings.ToLower(kbapp.AntagonistModel), "haiku") {
		t.Fatalf("AntagonistModel = %q, want a Haiku model", kbapp.AntagonistModel)
	}
	spy := &antagonistSpy{response: `{"refuted":false,"findings":[],"confidence":0.5}`}
	_ = kbapp.NewAntagonistService(spy).Challenge(context.Background(), antagonistFixtures()[1].req)

	if spy.lastReq.Model != kbapp.AntagonistModel {
		t.Errorf("request model = %q, want the pinned %q — the gate's rigour must not vary with the calling session's model",
			spy.lastReq.Model, kbapp.AntagonistModel)
	}
}

// TestAntagonistSystemPrompt_DemandsRefutationNotStyleReview covers AC2. The
// prompt is a fixed constant, so asserting its content is a real regression
// guard: a future edit that softens it into a code review fails here.
func TestAntagonistSystemPrompt_DemandsRefutationNotStyleReview(t *testing.T) {
	spy := &antagonistSpy{response: `{"refuted":false,"findings":[],"confidence":0.5}`}
	_ = kbapp.NewAntagonistService(spy).Challenge(context.Background(), antagonistFixtures()[1].req)

	system := spy.lastReq.System
	if system == "" {
		t.Fatal("antagonist must send a system prompt")
	}
	lower := strings.ToLower(system)
	for _, want := range []string{
		"refutar",          // the task is refutation
		"já foi produzido", // of an artefact that already exists
		"premissa",         // against the stated premise
		"consequência",     // reported as a concrete consequence
		"não é code review",
	} {
		if !strings.Contains(lower, strings.ToLower(want)) {
			t.Errorf("system prompt must state %q", want)
		}
	}
	// Style/quality review is explicitly ruled out, and a null result is
	// explicitly allowed so the model is not pushed into inventing findings.
	for _, want := range []string{"estilo", "formatação", "nomenclatura", "resultado nulo"} {
		if !strings.Contains(lower, want) {
			t.Errorf("system prompt must address %q to keep the pass off generic review", want)
		}
	}
	// The anti-false-positive calibration (CD-ANTAGONIST-PROMPT-RECALIBRATE)
	// is load-bearing: without it three unrelated backends refuted ~93% of
	// everything, including known-correct production code. A future edit that
	// drops the symmetric-verdict framing, the merge-blocking self-check, the
	// broken-environment exclusion or the silent-damage exception regresses
	// the gate back into noise, so each is pinned here.
	for _, want := range []string{
		"dois vereditos de igual valor", // both verdicts are first-class
		"bloquearia o merge",            // the human-reviewer self-check
		"ambiente quebrado",             // hypothesised broken worlds are not findings
		"dano silencioso",               // ...but unguarded silent damage still is
		"remoção ativa",                 // ...and so is removing a live mechanism unevidenced
	} {
		if !strings.Contains(lower, want) {
			t.Errorf("system prompt lost its false-positive calibration: missing %q", want)
		}
	}
	if !strings.Contains(system, `"refuted"`) || !strings.Contains(system, `"confidence"`) {
		t.Error("system prompt must specify the structured output schema (AC4)")
	}
}

// TestAntagonistService_OffSchemaResponsesAreIndeterminate covers AC4 + AC5:
// every way the model can deviate from the schema resolves to indeterminate,
// and none of them resolves to a clearance.
func TestAntagonistService_OffSchemaResponsesAreIndeterminate(t *testing.T) {
	cases := map[string]string{
		"free text":                    "Parece tudo certo, sem problemas relevantes.",
		"truncated json":               `{"refuted": true, "findings": ["algo`,
		"missing refuted":              `{"findings":[],"confidence":0.9}`,
		"missing confidence":           `{"refuted":false,"findings":[]}`,
		"confidence out of range":      `{"refuted":false,"findings":[],"confidence":7}`,
		"refuted without findings":     `{"refuted":true,"findings":[],"confidence":0.9}`,
		"refuted with blank findings":  `{"refuted":true,"findings":["  "],"confidence":0.9}`,
		"not refuted but has findings": `{"refuted":false,"findings":["isso quebra em concorrência"],"confidence":0.4}`,
		"empty response":               "",
	}
	for name, resp := range cases {
		t.Run(name, func(t *testing.T) {
			spy := &antagonistSpy{response: resp}
			got := kbapp.NewAntagonistService(spy).Challenge(context.Background(), antagonistFixtures()[1].req)

			if !got.IsIndeterminate() {
				t.Fatalf("outcome = %q, want indeterminate for an off-schema response", got.Outcome)
			}
			if got.Cleared() {
				t.Fatal("off-schema response reported as cleared — fail-open")
			}
			if got.Refuted != nil {
				t.Error("indeterminate must not expose a boolean verdict")
			}
			if got.Findings == nil {
				t.Error("Findings must be an empty slice, never nil, so the wire form is [] and not null")
			}
			if got.Reason == "" {
				t.Error("indeterminate must carry a reason")
			}
			// An off-schema answer must be distinguishable from a backend that
			// never answered — the two demand different reactions.
			if got.IndeterminateKind != kbapp.AntagonistOffSchema {
				t.Errorf("kind = %q, want off_schema", got.IndeterminateKind)
			}
		})
	}
}

// TestAntagonistService_IncompleteContractIsIndeterminate: a blank contract
// field means there was no real artefact to attack, so there is nothing to
// clear either.
func TestAntagonistService_IncompleteContractIsIndeterminate(t *testing.T) {
	full := antagonistFixtures()[1].req
	cases := map[string]kbapp.AntagonistRequest{
		"no problem context":     {ResolutionPremise: full.ResolutionPremise, ProducedResolution: full.ProducedResolution},
		"no premise":             {ProblemContext: full.ProblemContext, ProducedResolution: full.ProducedResolution},
		"no produced resolution": {ProblemContext: full.ProblemContext, ResolutionPremise: full.ResolutionPremise},
		"blank produced resolution": {
			ProblemContext: full.ProblemContext, ResolutionPremise: full.ResolutionPremise,
			ProducedResolution: "   \n\t ",
		},
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			spy := &antagonistSpy{response: `{"refuted":false,"findings":[],"confidence":0.9}`}
			got := kbapp.NewAntagonistService(spy).Challenge(context.Background(), req)

			if got.Cleared() {
				t.Fatal("an incomplete contract must never clear an artefact")
			}
			if !got.IsIndeterminate() {
				t.Errorf("outcome = %q, want indeterminate", got.Outcome)
			}
			if spy.calls != 0 {
				t.Error("an incomplete contract must not reach the model at all")
			}
			if got.IndeterminateKind != kbapp.AntagonistIncompleteContract {
				t.Errorf("kind = %q, want incomplete_contract", got.IndeterminateKind)
			}
		})
	}
}

// TestAntagonistVerdict_ZeroValueDoesNotClear guards the type itself: an
// unpopulated verdict (a struct someone forgot to fill, a decode that never
// ran) must read as unresolved, not as approval.
func TestAntagonistVerdict_ZeroValueDoesNotClear(t *testing.T) {
	var v kbapp.AntagonistVerdict
	if v.Cleared() {
		t.Error("the zero-valued verdict must not clear")
	}
	if !v.IsIndeterminate() {
		t.Error("the zero-valued verdict must read as indeterminate")
	}
	if v.IsRefuted() {
		t.Error("the zero-valued verdict must not claim a refutation either")
	}
}

// TestAntagonistService_NoBackendIsIndeterminate: a host with no Haiku-capable
// backend must surface an unresolved check, never a clean one.
func TestAntagonistService_NoBackendIsIndeterminate(t *testing.T) {
	got := kbapp.NewAntagonistService(nil).Challenge(context.Background(), antagonistFixtures()[1].req)
	if got.Cleared() || !got.IsIndeterminate() {
		t.Fatalf("outcome = %q, want indeterminate with no backend wired", got.Outcome)
	}

	// The composition-root selector degrades the same way when the claude CLI is
	// absent, instead of falling back to a backend that cannot serve Haiku.
	if _, err := claudecli.AntagonistInference().Complete(context.Background(),
		inference.CompletionRequest{Prompt: "x"}); err != nil && !claudecli.Available() {
		if !errors.Is(err, claudecli.ErrAntagonistBackendUnavailable) {
			t.Errorf("unavailable backend error = %v, want ErrAntagonistBackendUnavailable", err)
		}
	}
}

// TestAntagonistService_LiveHaiku runs the same AC6 corpus against the real
// pinned model. It is opt-in (UKAR_ANTAGONIST_LIVE=1) because it costs tokens
// and needs provider credentials, but it exists on purpose: fixtures backed by
// a fake prove the plumbing, and only a run against the real model can prove
// the system prompt actually refutes the wrong premise and stays silent on the
// sound one. Without this, "the fixtures validate the prompt" would be an
// unfalsifiable claim.
func TestAntagonistService_LiveHaiku(t *testing.T) {
	if os.Getenv("UKAR_ANTAGONIST_LIVE") != "1" {
		t.Skip("set UKAR_ANTAGONIST_LIVE=1 to validate the system prompt against the real pinned model")
	}
	if !claudecli.Available() {
		t.Skip("claude CLI not on PATH")
	}
	svc := kbapp.NewAntagonistService(claudecli.AntagonistInference())
	for _, f := range antagonistFixtures() {
		if !f.liveEligible {
			continue
		}
		t.Run(f.name, func(t *testing.T) {
			got := svc.Challenge(context.Background(), f.req)
			// A backend failure says nothing about the prompt. Reporting it as a
			// prompt regression would be the same confusion this gate exists to
			// prevent, one level up, so it skips loudly instead of failing.
			if got.IndeterminateKind == kbapp.AntagonistBackendFailure {
				t.Skipf("backend unavailable, prompt not exercised: %s", got.Reason)
			}
			if got.Outcome != f.wantOutcome {
				t.Errorf("live outcome = %q, want %q (findings=%v reason=%s)",
					got.Outcome, f.wantOutcome, got.Findings, got.Reason)
			}
		})
	}
}
