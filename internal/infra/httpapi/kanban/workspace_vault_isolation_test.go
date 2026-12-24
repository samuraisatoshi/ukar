package kbhttp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	cardtaskdomain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	kbhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/kanban"
	kbinfra "github.com/samuraisatoshi/ukar/internal/infra/kanban"
	vaultinfra "github.com/samuraisatoshi/ukar/internal/infra/vault"
)

type isoCardReader struct {
	cards map[string]kanban.Card
}

func (r isoCardReader) GetCard(_ context.Context, id string) (kanban.Card, error) {
	c, ok := r.cards[id]
	if !ok {
		return kanban.Card{}, os.ErrNotExist
	}
	return c, nil
}
func (r isoCardReader) ListCards(_ context.Context, _ kanban.CardFilter) ([]kanban.Card, error) {
	out := make([]kanban.Card, 0, len(r.cards))
	for _, c := range r.cards {
		out = append(out, c)
	}
	return out, nil
}

type isoGateRepo struct{}

func (isoGateRepo) SaveGate(context.Context, kanban.Gate) error                    { return nil }
func (isoGateRepo) ListGates(context.Context, string) ([]kanban.Gate, error)       { return nil, nil }
func (isoGateRepo) ListGatesByPhase(context.Context, string, string) ([]kanban.Gate, error) {
	return nil, nil
}

type isoTaskRepo struct {
	saved []cardtaskdomain.CardTask
}

func (r *isoTaskRepo) Save(_ context.Context, t cardtaskdomain.CardTask) error {
	r.saved = append(r.saved, t)
	return nil
}
func (r *isoTaskRepo) Update(context.Context, cardtaskdomain.CardTask) error { return nil }
func (r *isoTaskRepo) Get(context.Context, string) (cardtaskdomain.CardTask, error) {
	return cardtaskdomain.CardTask{}, os.ErrNotExist
}
func (r *isoTaskRepo) ListByCard(context.Context, string) ([]cardtaskdomain.CardTask, error) {
	return nil, nil
}
func (r *isoTaskRepo) ListByStatus(context.Context, cardtaskdomain.TaskStatus) ([]cardtaskdomain.CardTask, error) {
	return nil, nil
}
func (r *isoTaskRepo) Delete(context.Context, string) error            { return nil }
func (r *isoTaskRepo) AllValidated(context.Context, string) (bool, error) { return false, nil }

func isoPolicyV2(context.Context, string) wsdomain.CardPolicy { return wsdomain.CardPolicyV2 }

type isoVaultResolver struct {
	entries map[string]struct{ root, rel string }
}

func (r isoVaultResolver) VaultRootForWorkspace(_ context.Context, ws string) (string, string, bool) {
	e, ok := r.entries[ws]
	return e.root, e.rel, ok
}

func openIsoDocReader(dir string) (kbapp.DocTextReader, error) {
	repo, err := vaultinfra.NewFilesystemVaultRepository(dir)
	if err != nil {
		return nil, err
	}
	return kbinfra.NewVaultDocTextReader(repo), nil
}

func writeIsoDoc(t *testing.T, root, rel, body string) {
	t.Helper()
	full := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func isoCard(id, scopeDoc string) kanban.Card {
	return kanban.Card{
		ID:          id,
		Title:       "Test isolation card",
		Description: "Verify workspace vault isolation for card grooming and task decomposition across distinct repositories.",
		Status:      kanban.StatusGrooming,
		ScopeDoc:    scopeDoc,
		Criteria: []kanban.Criterion{
			{Description: "Reads the scope document from the request workspace vault."},
			{Description: "Never falls back to the boot vault on unresolved workspaces."},
		},
	}
}

func validSpecBody(deliveryOne, deliveryTwo string) string {
	return "# Spec\n\n## Problem\nThe reader mixes vaults.\n\n## Value\nEach workspace stays isolated.\n\n## Operation\n1. Resolve the workspace vault.\n2. Read the document safely.\n\n## Boundaries\nThis covers vault reads only.\n\n## Deliveries\n1. " + deliveryOne + "\n2. " + deliveryTwo + "\n"
}

func TestGroomingAndDecompose_UsePerRequestWorkspaceVault(t *testing.T) {
	bootVault := t.TempDir()
	wsARoot := t.TempDir()
	wsBRoot := t.TempDir()

	writeIsoDoc(t, bootVault, "12-Scope-Docs/CD-ISO.md", "invalid boot doc without sections")
	writeIsoDoc(t, filepath.Join(wsARoot, "obsidian-vault"), "12-Scope-Docs/CD-ISO.md", validSpecBody("Deliver alpha one.", "Deliver alpha two."))
	writeIsoDoc(t, filepath.Join(wsBRoot, "obsidian_vault"), "12-Scope-Docs/CD-ISO.md", validSpecBody("Deliver beta one.", "Deliver beta two."))

	bootReader, err := openIsoDocReader(bootVault)
	if err != nil {
		t.Fatalf("boot reader: %v", err)
	}
	resolver := isoVaultResolver{entries: map[string]struct{ root, rel string }{
		"WS-A": {root: wsARoot, rel: ""},
		"WS-B": {root: wsBRoot, rel: "obsidian_vault"},
	}}
	docFactory := func(ws string) kbapp.DocTextReader {
		return kbinfra.NewWorkspaceDocTextReader(resolver, openIsoDocReader, ws, bootReader)
	}

	taskRepos := map[string]*isoTaskRepo{"WS-A": {}, "WS-B": {}, "UNKNOWN": {}}
	cardMap := map[string]kanban.Card{"CD-ISO": isoCard("CD-ISO", "12-Scope-Docs/CD-ISO.md")}
	cardsFactory := func(string) kanban.CardReader { return isoCardReader{cards: cardMap} }
	tasksFactory := func(ws string) cardtaskdomain.CardTaskRepository { return taskRepos[ws] }

	mux := http.NewServeMux()
	intel := kbhttp.NewKanbanIntelHandlers(kbhttp.KanbanIntelDeps{
		WorkspaceID:      "BOOT",
		Gates:            isoGateRepo{},
		GatesFactory:     func(string) kanban.GateRepo { return isoGateRepo{} },
		CardsFactory:     cardsFactory,
		CardTasksFactory: tasksFactory,
		CardPolicy:       isoPolicyV2,
		DocReader:        bootReader,
		DocReaderFactory: docFactory,
	})
	intel.Register(mux)

	decompose := kbhttp.NewCardTaskDecomposeHandlers(cardsFactory, tasksFactory).
		WithDeliveriesFactory(isoPolicyV2, docFactory)
	decompose.Register(mux)

	// Decompose WS-A and WS-B read each workspace's own deliveries, never boot doc.
	for _, tc := range []struct {
		ws   string
		want string
	}{
		{"WS-A", "alpha"},
		{"WS-B", "beta"},
	} {
		req := httptest.NewRequest(http.MethodPost, "/tools/cardtask.decompose", bytes.NewBufferString(`{"card_id":"CD-ISO","workspace_id":"`+tc.ws+`"}`))
		req.Header.Set("X-Ukar-Workspace", tc.ws)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s decompose status=%d body=%s", tc.ws, rec.Code, rec.Body.String())
		}
		if len(taskRepos[tc.ws].saved) != 2 {
			t.Fatalf("%s saved %d tasks, want 2", tc.ws, len(taskRepos[tc.ws].saved))
		}
		if !strings.Contains(strings.ToLower(taskRepos[tc.ws].saved[0].Contract.CardSummary), tc.want) {
			t.Fatalf("%s task summary = %q, want substring %q", tc.ws, taskRepos[tc.ws].saved[0].Contract.CardSummary, tc.want)
		}
	}

	// Unknown workspace must fail closed on decompose (422), never reading boot doc.
	reqUnknown := httptest.NewRequest(http.MethodPost, "/tools/cardtask.decompose", bytes.NewBufferString(`{"card_id":"CD-ISO","workspace_id":"UNKNOWN"}`))
	reqUnknown.Header.Set("X-Ukar-Workspace", "UNKNOWN")
	recUnknown := httptest.NewRecorder()
	mux.ServeHTTP(recUnknown, reqUnknown)
	if recUnknown.Code != http.StatusUnprocessableEntity {
		t.Fatalf("UNKNOWN decompose status=%d body=%s, want 422", recUnknown.Code, recUnknown.Body.String())
	}
	if !strings.Contains(recUnknown.Body.String(), "UNKNOWN") {
		t.Fatalf("UNKNOWN decompose error should mention workspace, got %s", recUnknown.Body.String())
	}

	// Grooming-validate for WS-A sees its valid doc (no missing-doc or bad-doc order).
	gReq := httptest.NewRequest(http.MethodPost, "/tools/kanban.grooming-validate", bytes.NewBufferString(`{"card_id":"CD-ISO"}`))
	gReq.Header.Set("X-Ukar-Workspace", "WS-A")
	gRec := httptest.NewRecorder()
	mux.ServeHTTP(gRec, gReq)
	if gRec.Code != http.StatusOK {
		t.Fatalf("WS-A grooming-validate status=%d body=%s", gRec.Code, gRec.Body.String())
	}
	var gResp struct {
		Orders   []string `json:"orders"`
		Advisory []string `json:"advisory"`
	}
	if err := json.Unmarshal(gRec.Body.Bytes(), &gResp); err != nil {
		t.Fatalf("unmarshal grooming response: %v", err)
	}
	for _, o := range gResp.Orders {
		if strings.Contains(o, "does not exist") || strings.Contains(o, "missing") {
			t.Fatalf("WS-A grooming unexpectedly reported doc error: %v", gResp.Orders)
		}
	}

	// Grooming-validate for UNKNOWN records an advisory skip error naming UNKNOWN, never reads boot doc.
	gUnk := httptest.NewRequest(http.MethodPost, "/tools/kanban.grooming-validate", bytes.NewBufferString(`{"card_id":"CD-ISO"}`))
	gUnk.Header.Set("X-Ukar-Workspace", "UNKNOWN")
	gUnkRec := httptest.NewRecorder()
	mux.ServeHTTP(gUnkRec, gUnk)
	if gUnkRec.Code != http.StatusOK {
		t.Fatalf("UNKNOWN grooming-validate status=%d body=%s", gUnkRec.Code, gUnkRec.Body.String())
	}
	if !strings.Contains(gUnkRec.Body.String(), "vault root is not resolvable") {
		t.Fatalf("UNKNOWN grooming should report fail-closed vault error, got %s", gUnkRec.Body.String())
	}
}
