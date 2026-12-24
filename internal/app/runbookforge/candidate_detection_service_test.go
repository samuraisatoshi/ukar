package runbookforgeapp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/runbookforge"
)

const eligibleCmd = "python3 - <<'EOF'\nHOST='10.0.0.1'\nscan(HOST)\nprobe(HOST)\nEOF"

// ── fakes ───────────────────────────────────────────────────────────────

type fakeObsStore struct {
	rows         map[string]runbookforge.Observation // key = ws|hash
	searchResult []runbookforge.Observation
}

func newFakeObsStore() *fakeObsStore {
	return &fakeObsStore{rows: map[string]runbookforge.Observation{}}
}
func obsKey(ws, hash string) string { return ws + "|" + hash }

func (f *fakeObsStore) UpsertSighting(_ context.Context, obs runbookforge.Observation) (bool, runbookforge.Observation, error) {
	k := obsKey(obs.WorkspaceID, obs.OpSignatureHash)
	if existing, ok := f.rows[k]; ok {
		return false, existing, nil
	}
	f.rows[k] = obs
	return true, obs, nil
}
func (f *fakeObsStore) LinkCandidate(_ context.Context, ws, hash, candidateID string) error {
	k := obsKey(ws, hash)
	o, ok := f.rows[k]
	if !ok {
		return runbookforge.ErrObservationNotFound
	}
	o.CandidateID = candidateID
	f.rows[k] = o
	return nil
}
func (f *fakeObsStore) SearchSimilar(_ context.Context, _ string, _ []float32, _ int) ([]runbookforge.Observation, error) {
	return f.searchResult, nil
}

type fakeCandStore struct {
	byID   map[string]runbookforge.RunbookCandidate
	byHash map[string]string   // ws|hash -> id
	seen   map[string][]string // id -> occurrence IDs (idempotency)
}

func newFakeCandStore() *fakeCandStore {
	return &fakeCandStore{byID: map[string]runbookforge.RunbookCandidate{}, byHash: map[string]string{}, seen: map[string][]string{}}
}
func (f *fakeCandStore) CreateCandidate(_ context.Context, c runbookforge.RunbookCandidate) error {
	k := obsKey(c.WorkspaceID, c.OpSignatureHash)
	if _, ok := f.byHash[k]; ok {
		return runbookforge.ErrCandidateAlreadyExists
	}
	f.byID[c.ID] = c
	f.byHash[k] = c.ID
	f.seen[c.ID] = append([]string{}, c.SourceOccurrenceIDs...)
	return nil
}
func (f *fakeCandStore) IncrementCandidate(_ context.Context, id, occurrenceID, sample string) error {
	c, ok := f.byID[id]
	if !ok {
		return runbookforge.ErrCandidateNotFound
	}
	for _, o := range f.seen[id] {
		if o == occurrenceID {
			return nil // idempotent
		}
	}
	f.seen[id] = append(f.seen[id], occurrenceID)
	c.ReuseCount++
	c.SampleMasked = sample
	f.byID[id] = c
	return nil
}
func (f *fakeCandStore) GetCandidateByHash(_ context.Context, ws, hash string) (runbookforge.RunbookCandidate, error) {
	if id, ok := f.byHash[obsKey(ws, hash)]; ok {
		return f.byID[id], nil
	}
	return runbookforge.RunbookCandidate{}, runbookforge.ErrCandidateNotFound
}
func (f *fakeCandStore) GetCandidate(_ context.Context, _, id string) (runbookforge.RunbookCandidate, error) {
	if c, ok := f.byID[id]; ok {
		return c, nil
	}
	return runbookforge.RunbookCandidate{}, runbookforge.ErrCandidateNotFound
}
func (f *fakeCandStore) ListCandidates(_ context.Context, _ string, _ runbookforge.CandidateStatus) ([]runbookforge.RunbookCandidate, error) {
	out := make([]runbookforge.RunbookCandidate, 0, len(f.byID))
	for _, c := range f.byID {
		out = append(out, c)
	}
	return out, nil
}
func (f *fakeCandStore) SaveCandidate(_ context.Context, c runbookforge.RunbookCandidate) error {
	f.byID[c.ID] = c
	return nil
}

type fakeEmbedder struct{}

func (fakeEmbedder) Embed(_ context.Context, _ string) ([]float32, error) {
	return []float32{0.1, 0.2, 0.3}, nil
}
func (fakeEmbedder) EmbedBatch(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = []float32{0.1, 0.2, 0.3}
	}
	return out, nil
}
func (fakeEmbedder) Dimensions() int { return 3 }

type fakeLLM struct{ reply string }

func (f fakeLLM) Complete(_ context.Context, _ inference.CompletionRequest) (string, error) {
	return f.reply, nil
}

func newSvc() (*CandidateDetectionService, *fakeObsStore, *fakeCandStore) {
	obs := newFakeObsStore()
	cand := newFakeCandStore()
	return NewCandidateDetectionService(obs, cand, nil), obs, cand
}

// ── tests ───────────────────────────────────────────────────────────────

func TestObserve_FirstSighting_NoCandidate(t *testing.T) {
	svc, obs, cand := newSvc()
	svc.Observe(context.Background(), "WS", "occ-1", eligibleCmd)
	if len(cand.byID) != 0 {
		t.Errorf("first sighting must NOT create a candidate, got %d", len(cand.byID))
	}
	if len(obs.rows) != 1 {
		t.Errorf("first sighting must record exactly one observation, got %d", len(obs.rows))
	}
}

func TestObserve_SecondSighting_CreatesCandidate(t *testing.T) {
	svc, obs, cand := newSvc()
	svc.Observe(context.Background(), "WS", "occ-1", eligibleCmd)
	svc.Observe(context.Background(), "WS", "occ-2", eligibleCmd)
	if len(cand.byID) != 1 {
		t.Fatalf("second sighting must create one candidate, got %d", len(cand.byID))
	}
	var c runbookforge.RunbookCandidate
	for _, v := range cand.byID {
		c = v
	}
	if c.ReuseCount != 2 {
		t.Errorf("ReuseCount = %d, want 2", c.ReuseCount)
	}
	// Observation is linked to the candidate (alias index).
	for _, o := range obs.rows {
		if o.CandidateID != c.ID {
			t.Errorf("observation must be linked to candidate %q, got %q", c.ID, o.CandidateID)
		}
	}
}

func TestObserve_ThirdSighting_Increments(t *testing.T) {
	svc, _, cand := newSvc()
	svc.Observe(context.Background(), "WS", "occ-1", eligibleCmd)
	svc.Observe(context.Background(), "WS", "occ-2", eligibleCmd)
	svc.Observe(context.Background(), "WS", "occ-3", eligibleCmd)
	if len(cand.byID) != 1 {
		t.Fatalf("must still be a single candidate, got %d", len(cand.byID))
	}
	for _, c := range cand.byID {
		if c.ReuseCount != 3 {
			t.Errorf("ReuseCount = %d, want 3", c.ReuseCount)
		}
	}
}

func TestObserve_Ineligible_Ignored(t *testing.T) {
	svc, obs, cand := newSvc()
	svc.Observe(context.Background(), "WS", "occ-1", "git status")
	svc.Observe(context.Background(), "WS", "occ-2", "git status")
	if len(obs.rows) != 0 || len(cand.byID) != 0 {
		t.Errorf("ineligible command must be ignored, obs=%d cand=%d", len(obs.rows), len(cand.byID))
	}
}

func TestObserve_SameOccurrence_Idempotent(t *testing.T) {
	svc, _, cand := newSvc()
	svc.Observe(context.Background(), "WS", "occ-1", eligibleCmd)
	svc.Observe(context.Background(), "WS", "occ-1", eligibleCmd) // same execution re-observed
	if len(cand.byID) != 0 {
		t.Errorf("re-observing the SAME execution must not create a candidate, got %d", len(cand.byID))
	}
}

func TestObserve_FuzzyMerge_IncrementsExistingCandidate(t *testing.T) {
	svc, obs, cand := newSvc()
	svc.SetEmbedder(fakeEmbedder{})
	svc.SetLLM(fakeLLM{reply: `{"same_op": true, "confidence": 0.95}`})

	// Seed an existing candidate for a DIFFERENT op signature, with its
	// observation linked and returned by the similarity search.
	seed, _ := runbookforge.NewRunbookCandidate("WS", "seed", "python3 portscan skeleton", "sample", 2, []string{"s1", "s2"})
	_ = cand.CreateCandidate(context.Background(), seed)
	seedObs, _ := runbookforge.NewObservation("WS", "python3 portscan skeleton", "sample", "s1", []float32{0.1, 0.2, 0.3})
	seedObs.CandidateID = seed.ID
	obs.rows[obsKey("WS", seedObs.OpSignatureHash)] = seedObs
	obs.searchResult = []runbookforge.Observation{seedObs}

	// A brand-new op (different signature) that the LLM judges equivalent.
	svc.Observe(context.Background(), "WS", "occ-new", eligibleCmd)

	got := cand.byID[seed.ID]
	if got.ReuseCount != 3 {
		t.Errorf("fuzzy match must increment the existing candidate to 3, got %d", got.ReuseCount)
	}
	// The new signature is aliased onto the existing candidate.
	newHash := runbookforge.OpSignatureHash(Normalize(eligibleCmd))
	if obs.rows[obsKey("WS", newHash)].CandidateID != seed.ID {
		t.Errorf("new signature must be aliased to candidate %q", seed.ID)
	}
	// No second candidate was created.
	if len(cand.byID) != 1 {
		t.Errorf("fuzzy merge must not create a new candidate, got %d", len(cand.byID))
	}
}
