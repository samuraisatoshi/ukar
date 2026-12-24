package httpapi_test

// CD-GROOMING-DET-POLICY-VERSION: kanban.grooming-validate follows the card policy of the workspace.
// Policy v1 gives the golden answers (the answers before the epic). Policy v2 gives the shape check.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

func fixedPolicy(p workspace.CardPolicy) workspace.CardPolicySource {
	return func(context.Context, string) workspace.CardPolicy { return p }
}

func goldenCards(c goldenCase) func(string) kanban.CardReader {
	return func(string) kanban.CardReader { return antithesisTestCardReader{card: c.card} }
}

func goldenMeta() func(string) kanban.CardMetadataWriter {
	m := &goldenMetaRepo{}
	return func(string) kanban.CardMetadataWriter { return m }
}

func withPolicy(src workspace.CardPolicySource) func(*httpapi.KanbanIntelDeps) {
	return func(d *httpapi.KanbanIntelDeps) { d.CardPolicy = src }
}

// TestGroomingValidate_ExplicitV1MatchesTheGoldenFiles: a source that says v1 gives the golden answers,
// the same as a handler with no source at all.
func TestGroomingValidate_ExplicitV1MatchesTheGoldenFiles(t *testing.T) {
	for _, c := range goldenCases() {
		c := c
		t.Run(c.name, func(t *testing.T) {
			goldenCheck(t, "grooming_validate_"+c.name, runGoldenGrooming(t, c, withPolicy(fixedPolicy(workspace.CardPolicyV1))))
		})
	}
}

// TestGroomingValidate_AnyAnswerOtherThanV2IsV1: a wrong value from the source never moves a workspace to v2.
func TestGroomingValidate_AnyAnswerOtherThanV2IsV1(t *testing.T) {
	var big goldenCase
	for _, c := range goldenCases() {
		if c.name == "description_5000_chars" {
			big = c
		}
	}
	for _, junk := range []workspace.CardPolicy{"", "V2", "v3", " v2", "v2 "} {
		junk := junk
		t.Run(string(junk), func(t *testing.T) {
			goldenCheck(t, "grooming_validate_"+big.name, runGoldenGrooming(t, big, withPolicy(fixedPolicy(junk))))
		})
	}
}

// keysOf returns the top-level keys of a JSON object.
func keysOf(t *testing.T, body string) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatalf("the body is not a JSON object: %v (%s)", err, body)
	}
	return m
}

// TestGroomingValidate_ShapeFieldsAreSentOnlyUnderV2 checks every case: under v1 no shape field is in the answer,
// under v2 the shape is in every answer that is a verdict.
func TestGroomingValidate_ShapeFieldsAreSentOnlyUnderV2(t *testing.T) {
	for _, c := range goldenCases() {
		c := c
		t.Run(c.name, func(t *testing.T) {
			v1 := keysOf(t, runGoldenGrooming(t, c, withPolicy(fixedPolicy(workspace.CardPolicyV1))).Body)
			for _, k := range []string{"shape", "split_required", "orders"} {
				if _, has := v1[k]; has {
					t.Errorf("v1 answer has the field %q", k)
				}
			}
			v2 := runGoldenGrooming(t, c, withPolicy(fixedPolicy(workspace.CardPolicyV2)))
			if v2.Status != http.StatusOK {
				t.Fatalf("v2 status = %d", v2.Status)
			}
			keys := keysOf(t, v2.Body)
			for _, k := range []string{"shape", "split_required"} {
				if _, has := keys[k]; !has {
					t.Errorf("v2 answer has no field %q: %s", k, v2.Body)
				}
			}
		})
	}
}

// TestGroomingValidate_V2OrdersABigCardAndSkipsTheModel keeps the v2 behavior of the shape check.
func TestGroomingValidate_V2OrdersABigCardAndSkipsTheModel(t *testing.T) {
	for _, c := range goldenCases() {
		if c.name != "description_5000_chars" {
			continue
		}
		got := runGoldenGrooming(t, c, withPolicy(fixedPolicy(workspace.CardPolicyV2)))
		var a struct {
			Blocked       bool     `json:"blocked"`
			SplitRequired bool     `json:"split_required"`
			Orders        []string `json:"orders"`
		}
		if err := json.Unmarshal([]byte(got.Body), &a); err != nil {
			t.Fatal(err)
		}
		// A description of 5,000 characters gets the order to move the spec to a vault doc. It is not an epic. The card
		// has no ref either, so the order for the ref comes second (CD-GROOMING-DET-CARD-SUFFICIENCY).
		if !a.Blocked || a.SplitRequired || len(a.Orders) != 2 || got.ModelCalls != 0 || len(got.Gates) != 0 || len(got.Meta) != 0 {
			t.Fatalf("v2 big card: %+v, model calls %d, gates %d, meta %d", a, got.ModelCalls, len(got.Gates), len(got.Meta))
		}
	}
}

// policyRecorder is a source that records the workspace ids that it was asked about, and answers from a variable.
type policyRecorder struct {
	mu   sync.Mutex
	ids  []string
	then workspace.CardPolicy
}

func (p *policyRecorder) source() workspace.CardPolicySource {
	return func(_ context.Context, id string) workspace.CardPolicy {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.ids = append(p.ids, id)
		return p.then
	}
}

func (p *policyRecorder) set(v workspace.CardPolicy) { p.mu.Lock(); p.then = v; p.mu.Unlock() }

func (p *policyRecorder) seen() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.ids...)
}

// bigCase is a card that v1 sends to the model and v2 splits.
func bigCase(t *testing.T) goldenCase {
	t.Helper()
	for _, c := range goldenCases() {
		if c.name == "description_5000_chars" {
			return c
		}
	}
	t.Fatal("the case description_5000_chars is missing")
	return goldenCase{}
}

// TestGroomingValidate_ThePolicyChangeAppliesAtOnce: the handler asks the source on each request, so the owner
// can move a workspace in either direction and the next call follows, with no restart.
func TestGroomingValidate_ThePolicyChangeAppliesAtOnce(t *testing.T) {
	c := bigCase(t)
	rec := &policyRecorder{}
	for i, step := range []struct {
		policy workspace.CardPolicy
		v2     bool
	}{{workspace.CardPolicyV1, false}, {workspace.CardPolicyV2, true}, {workspace.CardPolicyV1, false}, {workspace.CardPolicyV2, true}} {
		rec.set(step.policy)
		got := runGoldenGrooming(t, c, withPolicy(rec.source()))
		_, hasShape := keysOf(t, got.Body)["shape"]
		if hasShape != step.v2 {
			t.Fatalf("call %d under %q: shape present = %v, want %v", i, step.policy, hasShape, step.v2)
		}
		if !step.v2 {
			goldenCheck(t, "grooming_validate_"+c.name, got) // the way back to v1 gives the golden answer again
		}
	}
}

// TestGroomingValidate_ThePolicyIsAskedForTheWorkspaceOfTheRequest: the X-Ukar-Workspace header decides.
func TestGroomingValidate_ThePolicyIsAskedForTheWorkspaceOfTheRequest(t *testing.T) {
	c := bigCase(t)
	rec := &policyRecorder{then: workspace.CardPolicyV1}
	mux := http.NewServeMux()
	reasoner := &sequencedInference{responses: []string{goldenClassifier}}
	d := httpapi.KanbanIntelDeps{
		WorkspaceID:  "WS-BOOT",
		Gates:        &goldenGateRepo{},
		Completer:    reasoner,
		CardPolicy:   rec.source(),
		CardsFactory: goldenCards(c),
		MetaFactory:  goldenMeta(),
	}
	httpapi.NewKanbanIntelHandlersWithClassifier(d, reasoner).Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, ws := range []string{"", "WS-OTHER"} {
		body, _ := json.Marshal(map[string]string{"card_id": "CD-GOLDEN-1"})
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/tools/kanban.grooming-validate", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if ws != "" {
			req.Header.Set("X-Ukar-Workspace", ws)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	got := rec.seen()
	if len(got) != 2 || got[0] != "WS-BOOT" || got[1] != "WS-OTHER" {
		t.Fatalf("the source was asked about %v, want [WS-BOOT WS-OTHER]", got)
	}
}

// storedRepo serves workspace records from a map. Only FindByID is used by the policy source.
type storedRepo struct {
	workspace.WorkspaceRepository
	byID map[string]*workspace.Workspace
	err  error
}

func (r storedRepo) FindByID(_ context.Context, id string) (*workspace.Workspace, error) {
	if r.err != nil {
		return nil, r.err
	}
	if w, ok := r.byID[id]; ok {
		return w, nil
	}
	return nil, workspace.ErrNotFound
}

// TestGroomingValidate_TheWorkspaceRecordDrivesThePolicy runs the real chain: the record of the workspace, the
// policy source of the application layer, and the handler. An old record has no key and is v1.
func TestGroomingValidate_TheWorkspaceRecordDrivesThePolicy(t *testing.T) {
	c := bigCase(t)
	ws, err := workspace.NewWorkspace("WS-BOOT", "boot", "/boot")
	if err != nil {
		t.Fatal(err)
	}
	repo := storedRepo{byID: map[string]*workspace.Workspace{"WS-BOOT": ws}}
	src := appworkspace.CardPolicySourceFor(repo)

	// An old record: no card_policy key.
	delete(ws.Metadata, workspace.MetadataKeyCardPolicy)
	goldenCheck(t, "grooming_validate_"+c.name, runGoldenGrooming(t, c, withPolicy(src)))

	// The owner moves the workspace to v2.
	if err := ws.SetCardPolicy(workspace.CardPolicyV2); err != nil {
		t.Fatal(err)
	}
	if _, has := keysOf(t, runGoldenGrooming(t, c, withPolicy(src)).Body)["shape"]; !has {
		t.Fatal("a v2 record must give the shape check")
	}

	// The owner moves it back to v1: the golden answer comes back.
	if err := ws.SetCardPolicy(workspace.CardPolicyV1); err != nil {
		t.Fatal(err)
	}
	goldenCheck(t, "grooming_validate_"+c.name, runGoldenGrooming(t, c, withPolicy(src)))

	// A value in the record that is not the exact string v2 is v1.
	for _, junk := range []interface{}{"V2", "v2 ", 2, true, nil} {
		ws.Metadata[workspace.MetadataKeyCardPolicy] = junk
		goldenCheck(t, "grooming_validate_"+c.name, runGoldenGrooming(t, c, withPolicy(src)))
	}

	// A read error gives v1, never v2.
	ws.Metadata[workspace.MetadataKeyCardPolicy] = "v2"
	failing := appworkspace.CardPolicySourceFor(storedRepo{byID: repo.byID, err: errors.New("db is down")})
	goldenCheck(t, "grooming_validate_"+c.name, runGoldenGrooming(t, c, withPolicy(failing)))
}
