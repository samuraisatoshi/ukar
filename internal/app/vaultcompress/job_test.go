package vaultcompress

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/vaultops"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/vault"
)

// --- fakes -------------------------------------------------------------

type fakeClock struct{ now time.Time }

func (f fakeClock) Now() time.Time { return f.now }

type fakeDocReader struct {
	mu      sync.Mutex
	docs    []vault.VaultDocument
	texts   map[string]string
	readErr map[string]error
	// block, when non-nil, is closed to let ReadRaw proceed — used to keep a
	// batch "running" long enough for an idempotent-Start assertion.
	block chan struct{}
}

func (f *fakeDocReader) ListDocuments(vault.ListDocumentsCmd) ([]vault.VaultDocument, error) {
	return f.docs, nil
}

func (f *fakeDocReader) ReadRaw(cmd vault.ReadRawCmd) (string, error) {
	if f.block != nil {
		<-f.block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, ok := f.readErr[cmd.Path]; ok {
		return "", err
	}
	return f.texts[cmd.Path], nil
}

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

type fakeJudge struct {
	verdictByHeading map[string]JudgeVerdict
}

func (f fakeJudge) Judge(_ context.Context, sec vaultops.NarrativeSection) (JudgeVerdict, error) {
	if v, ok := f.verdictByHeading[sec.Heading]; ok {
		return v, nil
	}
	return JudgeVerdict{Action: "keep"}, nil
}

const fixtureDoc = `---
card: CD-1
---

## Critérios

- [ ] Fazer X

## Decisão

Texto longo de decisão que o juiz vai condensar.
`

func fixtureCompressCard() kanban.Card {
	return kanban.Card{
		ID:    "CD-1",
		Title: "Card de teste",
		Criteria: []kanban.Criterion{
			{Description: "Fazer X"},
		},
	}
}

func waitDone(t *testing.T, m *CompressJobManager, jobID string) CompressJobView {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		view, ok := m.Status(jobID, "")
		if ok && view.Status == CompressJobDone {
			return view
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("job %s did not finish within deadline", jobID)
	return CompressJobView{}
}

// --- tests ---------------------------------------------------------------

func TestCompressJobManager_StartAndStatus(t *testing.T) {
	docs := &fakeDocReader{
		docs:  []vault.VaultDocument{{Path: "scope/CD-1.md"}},
		texts: map[string]string{"scope/CD-1.md": fixtureDoc},
	}
	cards := fakeCardReader{cards: map[string]kanban.Card{"CD-1": fixtureCompressCard()}}
	judge := fakeJudge{verdictByHeading: map[string]JudgeVerdict{
		"Decisão": {Action: "compress", Condensed: "Decisão condensada.", Rationale: "sem perda"},
	}}
	clock := fakeClock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}

	mgr := NewCompressJobManager(docs, cards, judge, clock)

	view, created, err := mgr.Start(context.Background(), "scope")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !created {
		t.Fatal("expected created=true on first Start")
	}
	if view.Status != CompressJobRunning {
		t.Fatalf("Status = %v, want running", view.Status)
	}

	final := waitDone(t, mgr, view.JobID)
	if len(final.Docs) != 1 {
		t.Fatalf("Docs = %d, want 1: %+v", len(final.Docs), final.Docs)
	}
	doc := final.Docs[0]
	if doc.Status != DocOK || doc.CardID != "CD-1" {
		t.Fatalf("doc = %+v, want Status=ok CardID=CD-1", doc)
	}
	if len(doc.Items) != 2 {
		t.Fatalf("Items = %d, want 2 (1 S1 checkbox + 1 S2 narrative-condense): %+v", len(doc.Items), doc.Items)
	}
	var sawCheckbox, sawNarrative bool
	for _, it := range doc.Items {
		switch it.Reason {
		case vaultops.ReasonMirrorCheckbox:
			sawCheckbox = true
		case vaultops.ReasonNarrativeCondense:
			sawNarrative = true
			if it.Replacement != "Decisão condensada." {
				t.Errorf("Replacement = %q, want the judge's condensed text", it.Replacement)
			}
			if it.Evidence.Rationale != "sem perda" {
				t.Errorf("Evidence.Rationale = %q, want the judge's rationale", it.Evidence.Rationale)
			}
		}
	}
	if !sawCheckbox || !sawNarrative {
		t.Fatalf("expected both an S1 checkbox item and an S2 narrative-condense item: %+v", doc.Items)
	}
}

func TestCompressJobManager_IdempotentStart(t *testing.T) {
	block := make(chan struct{})
	docs := &fakeDocReader{
		docs:  []vault.VaultDocument{{Path: "scope/CD-1.md"}},
		texts: map[string]string{"scope/CD-1.md": fixtureDoc},
		block: block,
	}
	cards := fakeCardReader{cards: map[string]kanban.Card{"CD-1": fixtureCompressCard()}}
	mgr := NewCompressJobManager(docs, cards, fakeJudge{}, fakeClock{now: time.Now()})

	first, created, err := mgr.Start(context.Background(), "scope")
	if err != nil || !created {
		t.Fatalf("first Start: created=%v err=%v", created, err)
	}

	second, created2, err := mgr.Start(context.Background(), "scope")
	if err != nil {
		t.Fatalf("second Start: %v", err)
	}
	if created2 {
		t.Fatal("expected created=false while the batch is still running")
	}
	if second.JobID != first.JobID {
		t.Fatalf("JobID = %q, want the same as the first Start (%q)", second.JobID, first.JobID)
	}

	close(block) // let the blocked ReadRaw proceed so the batch can finish
	waitDone(t, mgr, first.JobID)
}

func TestCompressJobManager_UnresolvedCardIsSkipped(t *testing.T) {
	docs := &fakeDocReader{
		docs:  []vault.VaultDocument{{Path: "kb/general.md"}},
		texts: map[string]string{"kb/general.md": "# Just a note\n\nNo card here.\n"},
	}
	mgr := NewCompressJobManager(docs, fakeCardReader{cards: map[string]kanban.Card{}}, fakeJudge{}, fakeClock{now: time.Now()})

	view, _, err := mgr.Start(context.Background(), "kb")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	final := waitDone(t, mgr, view.JobID)
	if len(final.Docs) != 1 || final.Docs[0].Status != DocSkipped {
		t.Fatalf("Docs = %+v, want 1 doc with Status=skipped", final.Docs)
	}
}

func TestCompressJobManager_ReadErrorIsRecorded(t *testing.T) {
	docs := &fakeDocReader{
		docs:    []vault.VaultDocument{{Path: "scope/broken.md"}},
		readErr: map[string]error{"scope/broken.md": context.DeadlineExceeded},
	}
	mgr := NewCompressJobManager(docs, fakeCardReader{cards: map[string]kanban.Card{}}, fakeJudge{}, fakeClock{now: time.Now()})

	view, _, err := mgr.Start(context.Background(), "scope")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	final := waitDone(t, mgr, view.JobID)
	if len(final.Docs) != 1 || final.Docs[0].Status != DocError || final.Docs[0].Error == "" {
		t.Fatalf("Docs = %+v, want 1 doc with Status=error and a non-empty Error", final.Docs)
	}
}

