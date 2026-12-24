package httpapi_test

// CD-GROOMING-DET-POLICY-VERSION: golden tests of kanban.grooming-validate under card policy v1.
// The golden files record what the handler answered BEFORE the epic EP-GROOMING-DETERMINISM: the status,
// the exact body, the gates that were saved (in order), the metadata that was written (in order) and the
// number of model calls. They were made by running this file with -update-golden at revision 85f40f5f,
// the tip of dev before the card shape check. A workspace on policy v1 must keep these answers byte for byte.
// This file must compile at that old revision: it uses only the API that existed there.

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

var updateGolden = flag.Bool("update-golden", false, "write the golden files of card policy v1 instead of comparing with them")

const goldenClassifier = `{
	"requires_sdd_tla": false,
	"reason": "simple card",
	"risk_factors": [],
	"complexity_profile": {
		"concurrency": "none", "state_machine": "none", "distribution": "none",
		"security": "none", "data_integrity": "none", "algorithmic": "none"
	}
}`

type goldenGate struct {
	Phase       string `json:"phase"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      string `json:"status"`
	Required    bool   `json:"required"`
}

type goldenMetaWrite struct {
	Card  string `json:"card"`
	Key   string `json:"key"`
	Value string `json:"value"`
}

// goldenAnswer is everything that a call of grooming-validate does that a caller can see or that is stored.
type goldenAnswer struct {
	Status     int               `json:"status"`
	Body       string            `json:"body"`
	Gates      []goldenGate      `json:"gates"`
	Meta       []goldenMetaWrite `json:"meta"`
	ModelCalls int               `json:"model_calls"`
}

type goldenGateRepo struct {
	mu    sync.Mutex
	saved []goldenGate
}

func (g *goldenGateRepo) SaveGate(_ context.Context, gate kanban.Gate) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.saved = append(g.saved, goldenGate{Phase: gate.Phase, Name: gate.Name, Description: gate.Description, Status: string(gate.Status), Required: gate.Required})
	return nil
}
func (g *goldenGateRepo) ListGates(context.Context, string) ([]kanban.Gate, error) { return nil, nil }
func (g *goldenGateRepo) ListGatesByPhase(context.Context, string, string) ([]kanban.Gate, error) {
	return nil, nil
}

type goldenMetaRepo struct {
	mu     sync.Mutex
	writes []goldenMetaWrite
}

func (m *goldenMetaRepo) SetMetadata(_ context.Context, cardID, key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes = append(m.writes, goldenMetaWrite{Card: cardID, Key: key, Value: value})
	return nil
}
func (m *goldenMetaRepo) GetMetadata(context.Context, string, string) (string, error) { return "", nil }

// goldenTasks serves a fixed list of cardtasks. grooming-validate calls only ListByCard.
type goldenTasks struct {
	cardtaskdomain.CardTaskRepository
	list []cardtaskdomain.CardTask
}

func (s goldenTasks) ListByCard(context.Context, string) ([]cardtaskdomain.CardTask, error) {
	return s.list, nil
}

type goldenCase struct {
	name  string
	card  kanban.Card
	tasks []cardtaskdomain.CardTask // nil: the handler has no cardtask repository
}

func goldenTaskList(statuses ...cardtaskdomain.TaskStatus) []cardtaskdomain.CardTask {
	out := make([]cardtaskdomain.CardTask, 0, len(statuses))
	for i, st := range statuses {
		out = append(out, cardtaskdomain.CardTask{ID: "T" + string(rune('A'+i)), CardID: "CD-GOLDEN-1", Status: st})
	}
	return out
}

func goldenCard(title, description string, criteria ...string) kanban.Card {
	c := kanban.Card{Title: title, Description: description}
	for _, d := range criteria {
		c.Criteria = append(c.Criteria, kanban.Criterion{Description: d})
	}
	return c
}

func goldenRepeat(s string, n int) string { return strings.Repeat(s, n) }

// goldenCases are the cards of the old format that the epic must not break. Each one is a shape that the new
// shape check treats differently: long text, text in Portuguese, no vault reference, plain text criteria,
// many criteria, many cardtasks, no cardtasks.
func goldenCases() []goldenCase {
	two := goldenTaskList(cardtaskdomain.StatusReady, cardtaskdomain.StatusReady)
	ptText := "Esta entrega descreve o fluxo de conciliação do caixa: o operador abre o turno, registra as entradas e as saídas, e fecha o dia com a conferência dos valores. "
	return []goldenCase{
		{"small_card_two_tasks", goldenCard("small card", "A short card that the grooming tool reads.", "The system does X under condition Y.", "The system rejects Z with an error."), two},
		{"small_card_empty_task_list", goldenCard("small card", "A short card that the grooming tool reads.", "The system does X under condition Y.", "The system rejects Z with an error."), []cardtaskdomain.CardTask{}},
		{"small_card_no_task_repository", goldenCard("small card", "A short card that the grooming tool reads.", "The system does X under condition Y.", "The system rejects Z with an error."), nil},
		{"description_1500_chars", goldenCard("long description", goldenRepeat("a", 1500), "The system does X under condition Y.", "The system rejects Z with an error."), two},
		{"description_5000_chars", goldenCard("very long description", goldenRepeat("a", 5000), "The system does X under condition Y.", "The system rejects Z with an error."), two},
		{"description_5000_chars_no_tasks", goldenCard("very long description", goldenRepeat("a", 5000), "The system does X under condition Y.", "The system rejects Z with an error."), []cardtaskdomain.CardTask{}},
		{"portuguese_text", goldenCard("fluxo de conciliação", goldenRepeat(ptText, 2), "O operador consegue fechar o dia com a conferência dos valores.", "O sistema recusa a saída sem saldo e mostra o motivo."), two},
		{"description_280_chars_no_reference", goldenCard("no vault reference", goldenRepeat("b", 280), "The system does X under condition Y.", "The system rejects Z with an error."), two},
		{"plain_text_criteria", goldenCard("plain text criteria", "Critérios de aceite:\n- O sistema registra a entrada.\n- O sistema recusa a saída sem saldo.\n"+goldenRepeat("c", 280)), two},
		{"seven_criteria_five_tasks", goldenCard("many criteria", "A card with many criteria and many tasks.",
			"criterion one is here", "criterion two is here", "criterion three is here", "criterion four is here",
			"criterion five is here", "criterion six is here", "criterion seven is here"),
			goldenTaskList(cardtaskdomain.StatusReady, cardtaskdomain.StatusReady, cardtaskdomain.StatusReady, cardtaskdomain.StatusReady, cardtaskdomain.StatusReady)},
		{"one_criterion_600_chars", goldenCard("long criterion", "A card with one long criterion.", goldenRepeat("d", 600), "The system rejects Z with an error."), two},
		{"six_criteria_four_tasks", goldenCard("at the limits", "A card at the old limits.",
			"criterion one is here", "criterion two is here", "criterion three is here", "criterion four is here",
			"criterion five is here", "criterion six is here"),
			goldenTaskList(cardtaskdomain.StatusReady, cardtaskdomain.StatusReady, cardtaskdomain.StatusReady, cardtaskdomain.StatusReady)},
		{"three_active_two_discarded_tasks", goldenCard("discarded tasks", "A card with discarded cardtasks.", "The system does X under condition Y.", "The system rejects Z with an error."),
			goldenTaskList(cardtaskdomain.StatusReady, cardtaskdomain.StatusReady, cardtaskdomain.StatusReady, cardtaskdomain.StatusDiscarded, cardtaskdomain.StatusDiscarded)},
		{"no_criteria", goldenCard("no criteria", "A card with no criteria at all."), two},
	}
}

// runGoldenGrooming posts grooming-validate for the card. mutate may change the handler dependencies; the old
// revision has no card policy, so the golden run passes nil.
func runGoldenGrooming(t *testing.T, c goldenCase, mutate func(*httpapi.KanbanIntelDeps)) goldenAnswer {
	t.Helper()
	gates, meta := &goldenGateRepo{}, &goldenMetaRepo{}
	reasoner := &sequencedInference{responses: []string{goldenClassifier}}
	d := httpapi.KanbanIntelDeps{
		WorkspaceID:  "WS-BOOT",
		Gates:        gates,
		Completer:    reasoner,
		CardsFactory: func(string) kanban.CardReader { return antithesisTestCardReader{card: c.card} },
		MetaFactory:  func(string) kanban.CardMetadataWriter { return meta },
	}
	if c.tasks != nil {
		d.CardTasksFactory = func(string) cardtaskdomain.CardTaskRepository { return goldenTasks{list: c.tasks} }
	}
	if mutate != nil {
		mutate(&d)
	}
	mux := http.NewServeMux()
	httpapi.NewKanbanIntelHandlersWithClassifier(d, reasoner).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp := postGroomingValidate(t, srv, "CD-GOLDEN-1")
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	reasoner.mu.Lock()
	calls := reasoner.calls
	reasoner.mu.Unlock()
	gates.mu.Lock()
	defer gates.mu.Unlock()
	meta.mu.Lock()
	defer meta.mu.Unlock()
	return goldenAnswer{Status: resp.StatusCode, Body: string(raw), Gates: nilToEmptyGates(gates.saved), Meta: nilToEmptyMeta(meta.writes), ModelCalls: calls}
}

func nilToEmptyGates(g []goldenGate) []goldenGate {
	if g == nil {
		return []goldenGate{}
	}
	return g
}

func nilToEmptyMeta(m []goldenMetaWrite) []goldenMetaWrite {
	if m == nil {
		return []goldenMetaWrite{}
	}
	return m
}

// goldenCheck writes the golden file (with -update-golden) or compares the answer with it, byte for byte.
func goldenCheck(t *testing.T, name string, got interface{}) {
	t.Helper()
	want, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	path := filepath.Join("testdata", "card_policy_v1", name+".json")
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	have, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden file %s is missing: %v (make it at revision 85f40f5f with -update-golden)", path, err)
	}
	if !bytes.Equal(have, want) {
		t.Fatalf("the answer changed from the golden file %s\n--- golden ---\n%s\n--- now ---\n%s", path, have, want)
	}
}

// TestGroomingValidate_PolicyV1MatchesTheGoldenFiles: a handler with no policy source is a v1 handler.
func TestGroomingValidate_PolicyV1MatchesTheGoldenFiles(t *testing.T) {
	for _, c := range goldenCases() {
		c := c
		t.Run(c.name, func(t *testing.T) {
			goldenCheck(t, "grooming_validate_"+c.name, runGoldenGrooming(t, c, nil))
		})
	}
}
