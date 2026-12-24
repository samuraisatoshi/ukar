package httpapi_test

// CD-GROOMING-DET-POLICY-VERSION, task T05: the whole chain, with the real workspace service, the real HTTP
// handlers and the real policy source.
//   - Wiring: registration, the owner update and the next call of both handlers (grooming-validate and next-step).
//   - Round trip: what a run under v2 stores is what a run under v1 stores, so a workspace that goes back to v1
//     finds nothing that it cannot read and keep.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	appkanban "github.com/samuraisatoshi/ukar/internal/app/kanban"
	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	wshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/workspace"
)

// wiringRepo is a workspace repository that works like the database: a read gives a copy, a save stores a copy,
// and an unknown id is ErrNotFound. Only FindByID and Save are used by the code under test.
type wiringRepo struct {
	workspace.WorkspaceRepository
	mu   sync.Mutex
	byID map[string]*workspace.Workspace
}

func newWiringRepo() *wiringRepo { return &wiringRepo{byID: map[string]*workspace.Workspace{}} }

func copyWorkspace(w *workspace.Workspace) *workspace.Workspace {
	c := *w
	c.Metadata = make(map[string]interface{}, len(w.Metadata))
	for k, v := range w.Metadata {
		c.Metadata[k] = v
	}
	return &c
}

func (r *wiringRepo) FindByID(_ context.Context, id string) (*workspace.Workspace, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	w, ok := r.byID[id]
	if !ok {
		return nil, workspace.ErrNotFound
	}
	return copyWorkspace(w), nil
}

func (r *wiringRepo) Save(_ context.Context, w *workspace.Workspace) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byID[w.ID.String()] = copyWorkspace(w)
	return nil
}

// seedOldWorkspace stores a record from before the setting: no card_policy key.
func (r *wiringRepo) seedOldWorkspace(t *testing.T, id string) {
	t.Helper()
	w, err := workspace.NewWorkspace(id, id, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	delete(w.Metadata, workspace.MetadataKeyCardPolicy)
	if err := r.Save(context.Background(), w); err != nil {
		t.Fatal(err)
	}
}

const wiringWS = "WS-BOOT"

// wiringHandlers are the two handlers that follow the policy. src is the policy source; nil is a handler with none.
type wiringHandlers struct {
	groom    *httptest.Server
	nextStep *httptest.Server
	gates    *goldenGateRepo
}

func buildWiringHandlers(t *testing.T, c goldenCase, src workspace.CardPolicySource) wiringHandlers {
	t.Helper()
	gates, meta := &goldenGateRepo{}, &goldenMetaRepo{}
	reasoner := &sequencedInference{responses: []string{goldenClassifier}}
	d := httpapi.KanbanIntelDeps{
		WorkspaceID: wiringWS, Gates: gates, Completer: reasoner, CardPolicy: src,
		CardsFactory: goldenCards(c), MetaFactory: func(string) kanban.CardMetadataWriter { return meta },
	}
	if c.tasks != nil {
		d.CardTasksFactory = func(string) cardtaskdomain.CardTaskRepository { return goldenTasks{list: c.tasks} }
	}
	groomMux := http.NewServeMux()
	httpapi.NewKanbanIntelHandlersWithClassifier(d, reasoner).Register(groomMux)

	gov := appkanban.NewGovernanceService(antithesisTestCardReader{card: c.card}, gates, nil, nil, nil, nil)
	if src != nil {
		gov.WithCardPolicyV2(appworkspace.CardPolicyV2Check(src, wiringWS))
	}
	stepMux := http.NewServeMux()
	httpapi.NewKanbanHandlers(httpapi.KanbanDeps{Gov: gov, WorkspaceID: wiringWS}).RegisterRoutes(stepMux)

	h := wiringHandlers{groom: httptest.NewServer(groomMux), nextStep: httptest.NewServer(stepMux), gates: gates}
	t.Cleanup(func() { h.groom.Close(); h.nextStep.Close() })
	return h
}

// groomBody posts grooming-validate and returns the exact body.
func (h wiringHandlers) groomBody(t *testing.T) string {
	t.Helper()
	resp := postGroomingValidate(t, h.groom, "CD-GOLDEN-1")
	defer resp.Body.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("grooming-validate status = %d: %s", resp.StatusCode, buf.String())
	}
	return buf.String()
}

// stepDescription posts kanban.next-step and returns the description of the action.
func (h wiringHandlers) stepDescription(t *testing.T) string {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"card_id": "CD-GOLDEN-1"})
	req, _ := http.NewRequest(http.MethodPost, h.nextStep.URL+"/tools/kanban.next-step", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var a struct {
		Description string `json:"Description"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&a); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("next-step status = %d, decode error = %v", resp.StatusCode, err)
	}
	return a.Description
}

func hasShape(t *testing.T, body string) bool {
	t.Helper()
	_, has := keysOf(t, body)["shape"]
	return has
}

// ownerUpdate is the owner action through the real HTTP handler of workspace.update.
func ownerUpdate(t *testing.T, ws *wshttp.WorkspaceHandlers, value string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"id": wiringWS, "card_policy": value})
	mux := http.NewServeMux()
	ws.Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/workspace.update", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("workspace.update card_policy=%s: status %d: %s", value, rec.Code, rec.Body.String())
	}
}

const v1StepText = "Move to grooming to define spec and acceptance criteria."

// TestPolicyWiring_RegistrationOwnerUpdateAndBothHandlers: v2 after registration, v1 after the owner sets v1,
// and v2 again. Both handlers follow each change on the next call, with no restart.
func TestPolicyWiring_RegistrationOwnerUpdateAndBothHandlers(t *testing.T) {
	big := bigCase(t)
	big.card.Status = kanban.StatusBacklog // the next-step handler reads the status of the same card
	repo := newWiringRepo()
	svc := appworkspace.NewWorkspaceService(repo, nil)
	owner := wshttp.NewWorkspaceHandlers(svc, nil)
	h := buildWiringHandlers(t, big, appworkspace.CardPolicySourceFor(repo))

	if _, err := svc.Register(context.Background(), wiringWS, "boot", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	expect := func(step string, v2 bool) {
		t.Helper()
		body := h.groomBody(t)
		if hasShape(t, body) != v2 {
			t.Fatalf("%s: grooming-validate has the shape = %v, want %v: %s", step, hasShape(t, body), v2, body)
		}
		desc := h.stepDescription(t)
		if got := strings.Contains(desc, kanban.CardShapeRule()); got != v2 {
			t.Fatalf("%s: next-step has the rule = %v, want %v: %q", step, got, v2, desc)
		}
		if !v2 {
			goldenCheck(t, "grooming_validate_"+big.name, runGoldenGrooming(t, big, withPolicy(appworkspace.CardPolicySourceFor(repo))))
			if desc != v1StepText {
				t.Fatalf("%s: the v1 step text = %q, want %q", step, desc, v1StepText)
			}
		}
	}
	expect("after registration", true)
	if len(h.gates.saved) != 0 {
		t.Fatalf("under v2 a split card and a next-step saved gates: %v", h.gates.saved)
	}
	ownerUpdate(t, owner, "v1")
	expect("after the owner sets v1", false)
	ownerUpdate(t, owner, "v2")
	expect("after the owner sets v2 again", true)
}

// TestPolicyWiring_AnOldWorkspaceStaysV1ThroughASecondRegistration: a record with no key is v1, and registering
// the same workspace again does not move it to v2.
func TestPolicyWiring_AnOldWorkspaceStaysV1ThroughASecondRegistration(t *testing.T) {
	big := bigCase(t)
	big.card.Status = kanban.StatusBacklog
	repo := newWiringRepo()
	repo.seedOldWorkspace(t, wiringWS)
	svc := appworkspace.NewWorkspaceService(repo, nil)
	h := buildWiringHandlers(t, big, appworkspace.CardPolicySourceFor(repo))

	for _, step := range []string{"an old record", "after a second registration"} {
		if hasShape(t, h.groomBody(t)) || strings.Contains(h.stepDescription(t), kanban.CardShapeRule()) {
			t.Fatalf("%s must be v1", step)
		}
		if _, err := svc.Register(context.Background(), wiringWS, "boot", t.TempDir()); err != nil {
			t.Fatal(err)
		}
	}
}

// TestPolicyWiring_WithNoPolicySourceBothHandlersUseV1: no source means v1, even for a big card that v2 would split.
func TestPolicyWiring_WithNoPolicySourceBothHandlersUseV1(t *testing.T) {
	big := bigCase(t)
	big.card.Status = kanban.StatusBacklog
	h := buildWiringHandlers(t, big, nil)
	if hasShape(t, h.groomBody(t)) {
		t.Fatal("grooming-validate with no policy source sent the shape")
	}
	if got := h.stepDescription(t); got != v1StepText {
		t.Fatalf("next-step with no policy source = %q, want %q", got, v1StepText)
	}
}

// --- Round trip -----------------------------------------------------------------------------------------------

// storeGates is a gate repository that works like the database: a gate is stored once for a phase and a name.
type storeGates struct {
	mu    sync.Mutex
	order []string
	byKey map[string]goldenGate
}

func (g *storeGates) SaveGate(_ context.Context, gate kanban.Gate) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.byKey == nil {
		g.byKey = map[string]goldenGate{}
	}
	key := gate.Phase + "/" + gate.Name
	if _, seen := g.byKey[key]; !seen {
		g.order = append(g.order, key)
	}
	g.byKey[key] = goldenGate{Phase: gate.Phase, Name: gate.Name, Description: gate.Description, Status: string(gate.Status), Required: gate.Required}
	return nil
}
func (g *storeGates) ListGates(context.Context, string) ([]kanban.Gate, error) { return nil, nil }
func (g *storeGates) ListGatesByPhase(context.Context, string, string) ([]kanban.Gate, error) {
	return nil, nil
}

func (g *storeGates) snapshot() []goldenGate {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := []goldenGate{}
	for _, k := range g.order {
		out = append(out, g.byKey[k])
	}
	return out
}

// storeMeta is a metadata store that works like the database: a write replaces the value, and a read gives it back.
// So a run that reads what an earlier run wrote behaves as it does in production (the classifier cache).
type storeMeta struct {
	mu sync.Mutex
	kv map[string]string
}

func (m *storeMeta) SetMetadata(_ context.Context, cardID, key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.kv == nil {
		m.kv = map[string]string{}
	}
	m.kv[cardID+"/"+key] = value
	return nil
}

func (m *storeMeta) GetMetadata(_ context.Context, cardID, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.kv[cardID+"/"+key], nil
}

func (m *storeMeta) snapshot() map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]string{}
	for k, v := range m.kv {
		out[k] = v
	}
	return out
}

type stores struct {
	gates *storeGates
	meta  *storeMeta
}

func newStores() stores { return stores{gates: &storeGates{}, meta: &storeMeta{}} }

type snapshot struct {
	Gates []goldenGate      `json:"gates"`
	Meta  map[string]string `json:"meta"`
}

func (s stores) snap() snapshot { return snapshot{Gates: s.gates.snapshot(), Meta: s.meta.snapshot()} }

func (s snapshot) empty() bool { return len(s.Gates) == 0 && len(s.Meta) == 0 }

// runOn posts grooming-validate under the given policy on the given stores. It returns the body and the model calls.
func runOn(t *testing.T, c goldenCase, p workspace.CardPolicy, st stores) (string, int) {
	t.Helper()
	reasoner := &sequencedInference{responses: []string{goldenClassifier}}
	d := httpapi.KanbanIntelDeps{
		WorkspaceID: wiringWS, Gates: st.gates, Completer: reasoner, CardPolicy: fixedPolicy(p),
		CardsFactory: goldenCards(c), MetaFactory: func(string) kanban.CardMetadataWriter { return st.meta },
	}
	if c.tasks != nil {
		d.CardTasksFactory = func(string) cardtaskdomain.CardTaskRepository { return goldenTasks{list: c.tasks} }
	}
	mux := http.NewServeMux()
	httpapi.NewKanbanIntelHandlersWithClassifier(d, reasoner).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	resp := postGroomingValidate(t, srv, "CD-GOLDEN-1")
	defer resp.Body.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	reasoner.mu.Lock()
	defer reasoner.mu.Unlock()
	return buf.String(), reasoner.calls
}

func asJSON(t *testing.T, v interface{}) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestPolicyRoundTrip_AV2RunStoresWhatAV1RunStores: for every card of the old format, a run under v2 writes the
// same gates and the same metadata as a run under v1, or it writes nothing at all (a card with orders). A later run
// under v1 then reads that data and gives the same answer, and the same stored data, as after a run under v1.
// The cards of the old format have no ref, so under v2 they get orders at once. The same cards with what a sufficient
// card has (sufficientVariants) go through the model path under v2, and that path writes what v1 writes.
func TestPolicyRoundTrip_AV2RunStoresWhatAV1RunStores(t *testing.T) {
	for _, c := range append(goldenCases(), sufficientVariants()...) {
		c := c
		t.Run(c.name, func(t *testing.T) {
			cardBefore := asJSON(t, c.card)

			a := newStores() // v1 then v1
			_, _ = runOn(t, c, workspace.CardPolicyV1, a)
			afterFirstV1 := a.snap()
			bodyA2, _ := runOn(t, c, workspace.CardPolicyV1, a)
			afterSecondV1 := a.snap()

			b := newStores() // v2 then v1
			body2, calls2 := runOn(t, c, workspace.CardPolicyV2, b)
			afterV2 := b.snap()
			bodyB2, _ := runOn(t, c, workspace.CardPolicyV1, b)
			afterV2ThenV1 := b.snap()

			if hasShape(t, bodyB2) || hasShape(t, bodyA2) {
				t.Fatal("a run under v1 sent the shape")
			}
			if strings.Contains(body2, `"orders":`) {
				// A card with orders: v2 wrote nothing and called no model, so the run under v1 is a first run.
				if !afterV2.empty() || calls2 != 0 {
					t.Fatalf("a card with orders under v2 wrote data or called the model: %s, %d calls", asJSON(t, afterV2), calls2)
				}
				if asJSON(t, afterV2ThenV1) != asJSON(t, afterFirstV1) {
					t.Fatalf("a card with orders under v2 left data: v2 then v1 = %s, v1 alone = %s", asJSON(t, afterV2ThenV1), asJSON(t, afterFirstV1))
				}
			} else {
				if asJSON(t, afterV2) != asJSON(t, afterFirstV1) {
					t.Fatalf("v2 wrote other data than v1:\n v2 %s\n v1 %s", asJSON(t, afterV2), asJSON(t, afterFirstV1))
				}
				if bodyB2 != bodyA2 {
					t.Fatalf("v1 after v2 answers other than v1 after v1:\n after v2 %s\n after v1 %s", bodyB2, bodyA2)
				}
				if asJSON(t, afterV2ThenV1) != asJSON(t, afterSecondV1) {
					t.Fatalf("the stored data after v2 then v1 differs from v1 then v1:\n %s\n %s", asJSON(t, afterV2ThenV1), asJSON(t, afterSecondV1))
				}
			}
			if cardAfter := asJSON(t, c.card); cardAfter != cardBefore {
				t.Fatalf("the card changed: %s -> %s", cardBefore, cardAfter)
			}
		})
	}
}
