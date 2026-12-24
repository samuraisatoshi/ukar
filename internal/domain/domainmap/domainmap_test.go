package domainmap_test

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ---------------------------------------------------------------------------
// Compile-time interface assertions
// ---------------------------------------------------------------------------

// Verify that the in-memory fakes defined below satisfy the domain ports. These
// assertions produce a compile error (not a runtime panic) if a fake drifts
// from its interface.
var (
	_ domainmap.Extractor    = (*fakeExtractor)(nil)
	_ domainmap.EntityReader = (*fakeEntityStore)(nil)
	_ domainmap.EntityWriter = (*fakeEntityStore)(nil)
	_ domainmap.Extractor    = (*domainmap.CompositeExtractor)(nil)
)

// ---------------------------------------------------------------------------
// NewCodeEntity tests
// ---------------------------------------------------------------------------

func TestNewCodeEntity_RejectsEmptyFQN(t *testing.T) {
	_, err := domainmap.NewCodeEntity(
		"", domainmap.EntityKindFunc,
		"Foo", "mypkg", "foo.go", 1,
		"ws-1", "",
		nil,
	)
	if !errors.Is(err, domainmap.ErrEmptyFQN) {
		t.Fatalf("expected ErrEmptyFQN, got %v", err)
	}
}

func TestNewCodeEntity_AcceptsValidFQN(t *testing.T) {
	e, err := domainmap.NewCodeEntity(
		"mypkg.Foo", domainmap.EntityKindFunc,
		"Foo", "mypkg", "foo.go", 10,
		"ws-1", "emb-42",
		map[string]string{"visibility": "exported"},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if e.FQN != "mypkg.Foo" {
		t.Errorf("FQN: got %q, want %q", e.FQN, "mypkg.Foo")
	}
	if e.Kind != domainmap.EntityKindFunc {
		t.Errorf("Kind: got %q, want %q", e.Kind, domainmap.EntityKindFunc)
	}
}

// TestNewCodeEntity_MetadataCopy verifies that mutating the input map after
// construction does not affect the entity's Metadata.
func TestNewCodeEntity_MetadataCopy(t *testing.T) {
	input := map[string]string{"key": "original"}
	e, err := domainmap.NewCodeEntity(
		"mypkg.Bar", domainmap.EntityKindStruct,
		"Bar", "mypkg", "bar.go", 5,
		"ws-1", "",
		input,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Mutate the original map.
	input["key"] = "mutated"
	input["extra"] = "added"

	if got := e.Metadata["key"]; got != "original" {
		t.Errorf("Metadata[key]: got %q, want %q (aliasing detected)", got, "original")
	}
	if _, present := e.Metadata["extra"]; present {
		t.Error("Metadata contains key added after construction (aliasing detected)")
	}
}

// TestNewCodeEntity_NilMetadata ensures nil metadata is handled gracefully.
func TestNewCodeEntity_NilMetadata(t *testing.T) {
	e, err := domainmap.NewCodeEntity(
		"mypkg.Baz", domainmap.EntityKindConst,
		"Baz", "mypkg", "baz.go", 3,
		"ws-2", "",
		nil,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if e.Metadata == nil {
		t.Error("expected non-nil Metadata map, got nil")
	}
}

// ---------------------------------------------------------------------------
// NewRelation tests
// ---------------------------------------------------------------------------

func TestNewRelation_ClampsConfidenceAboveOne(t *testing.T) {
	r, err := domainmap.NewRelation(
		"pkg.A", "pkg.B",
		domainmap.RelationKindCalls,
		1.5, nil,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.Confidence != 1.0 {
		t.Errorf("Confidence: got %v, want 1.0", r.Confidence)
	}
}

func TestNewRelation_ClampsConfidenceBelowZero(t *testing.T) {
	r, err := domainmap.NewRelation(
		"pkg.A", "pkg.B",
		domainmap.RelationKindImports,
		-0.2, nil,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.Confidence != 0.0 {
		t.Errorf("Confidence: got %v, want 0.0", r.Confidence)
	}
}

func TestNewRelation_AcceptsValidConfidence(t *testing.T) {
	r, err := domainmap.NewRelation(
		"pkg.A", "pkg.B",
		domainmap.RelationKindImplements,
		0.75, nil,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.Confidence != 0.75 {
		t.Errorf("Confidence: got %v, want 0.75", r.Confidence)
	}
}

func TestNewRelation_RejectsInvalidKind(t *testing.T) {
	_, err := domainmap.NewRelation(
		"pkg.A", "pkg.B",
		domainmap.RelationKind("unknown_kind"),
		0.5, nil,
	)
	if !errors.Is(err, domainmap.ErrInvalidRelationKind) {
		t.Fatalf("expected ErrInvalidRelationKind, got %v", err)
	}
}

func TestNewRelation_MetadataCopy(t *testing.T) {
	input := map[string]string{"src": "ast"}
	r, err := domainmap.NewRelation(
		"pkg.X", "pkg.Y",
		domainmap.RelationKindEmbeds,
		0.9, input,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	input["src"] = "modified"
	if got := r.Metadata["src"]; got != "ast" {
		t.Errorf("Metadata[src]: got %q, want %q (aliasing detected)", got, "ast")
	}
}

// ---------------------------------------------------------------------------
// All declared RelationKind values must be accepted
// ---------------------------------------------------------------------------

func TestNewRelation_AllKindsAccepted(t *testing.T) {
	kinds := []domainmap.RelationKind{
		domainmap.RelationKindImplements,
		domainmap.RelationKindEmbeds,
		domainmap.RelationKindCalls,
		domainmap.RelationKindImports,
		domainmap.RelationKindDepends,
		domainmap.RelationKindReferences,
	}
	for _, k := range kinds {
		_, err := domainmap.NewRelation("a", "b", k, 0.5, nil)
		if err != nil {
			t.Errorf("RelationKind %q unexpectedly rejected: %v", k, err)
		}
	}
}

// ---------------------------------------------------------------------------
// In-memory fakes and port round-trip tests
// ---------------------------------------------------------------------------

// fakeExtractor is an in-memory Extractor that returns a predetermined result.
type fakeExtractor struct {
	result domainmap.ExtractResult
	err    error
}

func (f *fakeExtractor) Extract(_ context.Context, _ domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	return f.result, f.err
}

// fakeEntityStore is an in-memory implementation of EntityReader + EntityWriter.
type fakeEntityStore struct {
	data map[string]domainmap.CodeEntity // key: fqn+"@"+workspaceID
}

func newFakeEntityStore() *fakeEntityStore {
	return &fakeEntityStore{data: make(map[string]domainmap.CodeEntity)}
}

func storeKey(fqn, workspaceID string) string { return fqn + "@" + workspaceID }

func (s *fakeEntityStore) Save(_ context.Context, e domainmap.CodeEntity) error {
	s.data[storeKey(e.FQN, e.WorkspaceID)] = e
	return nil
}

func (s *fakeEntityStore) Delete(_ context.Context, fqn, workspaceID string) error {
	delete(s.data, storeKey(fqn, workspaceID))
	return nil
}

func (s *fakeEntityStore) DeleteAll(_ context.Context, workspaceID string) error {
	for k, v := range s.data {
		if v.WorkspaceID == workspaceID {
			delete(s.data, k)
		}
	}
	return nil
}

func (s *fakeEntityStore) Get(_ context.Context, fqn, workspaceID string) (domainmap.CodeEntity, error) {
	e, ok := s.data[storeKey(fqn, workspaceID)]
	if !ok {
		return domainmap.CodeEntity{}, domainmap.ErrNotFound
	}
	return e, nil
}

func (s *fakeEntityStore) List(_ context.Context, workspaceID string) ([]domainmap.CodeEntity, error) {
	var out []domainmap.CodeEntity
	for _, v := range s.data {
		if v.WorkspaceID == workspaceID {
			out = append(out, v)
		}
	}
	return out, nil
}

func (s *fakeEntityStore) ListByFile(_ context.Context, workspaceID, file string) ([]domainmap.CodeEntity, error) {
	var out []domainmap.CodeEntity
	for _, v := range s.data {
		if v.WorkspaceID == workspaceID && v.File == file {
			out = append(out, v)
		}
	}
	return out, nil
}

// TestEntityStore_RoundTrip verifies Save → Get and Delete paths via the fake.
func TestEntityStore_RoundTrip(t *testing.T) {
	ctx := context.Background()
	store := newFakeEntityStore()

	e, err := domainmap.NewCodeEntity(
		"mypkg.Service", domainmap.EntityKindInterface,
		"Service", "mypkg", "service.go", 1,
		"ws-rt", "",
		map[string]string{"layer": "domain"},
	)
	if err != nil {
		t.Fatalf("NewCodeEntity: %v", err)
	}

	// Save and retrieve.
	if err := store.Save(ctx, e); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := store.Get(ctx, e.FQN, e.WorkspaceID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.FQN != e.FQN {
		t.Errorf("Get FQN: got %q, want %q", got.FQN, e.FQN)
	}
	if got.Metadata["layer"] != "domain" {
		t.Errorf("Metadata[layer]: got %q, want %q", got.Metadata["layer"], "domain")
	}

	// Delete and expect ErrNotFound.
	if err := store.Delete(ctx, e.FQN, e.WorkspaceID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, err = store.Get(ctx, e.FQN, e.WorkspaceID)
	if !errors.Is(err, domainmap.ErrNotFound) {
		t.Errorf("after Delete: expected ErrNotFound, got %v", err)
	}
}

// TestEntityStore_List verifies workspace-scoped listing.
func TestEntityStore_List(t *testing.T) {
	ctx := context.Background()
	store := newFakeEntityStore()

	for i, fqn := range []string{"pkg.A", "pkg.B", "pkg.C"} {
		e, _ := domainmap.NewCodeEntity(fqn, domainmap.EntityKindFunc, fqn, "pkg", "f.go", i+1, "ws-list", "", nil)
		_ = store.Save(ctx, e)
	}
	// Entity in a different workspace — must not appear.
	other, _ := domainmap.NewCodeEntity("pkg.D", domainmap.EntityKindFunc, "D", "pkg", "f.go", 4, "ws-other", "", nil)
	_ = store.Save(ctx, other)

	list, err := store.List(ctx, "ws-list")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 3 {
		t.Errorf("List count: got %d, want 3", len(list))
	}
}

// TestFakeExtractor_RoundTrip exercises the fakeExtractor and CompositeExtractor.
func TestFakeExtractor_RoundTrip(t *testing.T) {
	ctx := context.Background()

	ent, _ := domainmap.NewCodeEntity("pkg.Handler", domainmap.EntityKindStruct, "Handler", "pkg", "h.go", 1, "ws-ex", "", nil)
	rel, _ := domainmap.NewRelation("pkg.Handler", "pkg.Service", domainmap.RelationKindImplements, 1.0, nil)

	fake := &fakeExtractor{result: domainmap.ExtractResult{
		Entities:  []domainmap.CodeEntity{ent},
		Relations: []domainmap.Relation{rel},
	}}

	// Direct call.
	res, err := fake.Extract(ctx, domainmap.ExtractOptions{Mode: domainmap.ExtractModeSyntax, Root: ".", WorkspaceID: "ws-ex"})
	if err != nil {
		t.Fatalf("fakeExtractor.Extract: %v", err)
	}
	if len(res.Entities) != 1 || res.Entities[0].FQN != "pkg.Handler" {
		t.Errorf("unexpected entities: %+v", res.Entities)
	}
	if len(res.Relations) != 1 || res.Relations[0].Kind != domainmap.RelationKindImplements {
		t.Errorf("unexpected relations: %+v", res.Relations)
	}
}

// TestCompositeExtractor_DispatchByLanguage verifies language-keyed dispatch.
func TestCompositeExtractor_DispatchByLanguage(t *testing.T) {
	ctx := context.Background()

	goEnt, _ := domainmap.NewCodeEntity("go.Foo", domainmap.EntityKindFunc, "Foo", "go", "foo.go", 1, "ws", "", nil)
	pyEnt, _ := domainmap.NewCodeEntity("py.Bar", domainmap.EntityKindFunc, "Bar", "py", "bar.py", 1, "ws", "", nil)

	goFake := &fakeExtractor{result: domainmap.ExtractResult{Entities: []domainmap.CodeEntity{goEnt}}}
	pyFake := &fakeExtractor{result: domainmap.ExtractResult{Entities: []domainmap.CodeEntity{pyEnt}}}

	ce := domainmap.NewCompositeExtractor(map[string]domainmap.Extractor{
		"go":     goFake,
		"python": pyFake,
	})

	opts := domainmap.ExtractOptions{Root: ".", WorkspaceID: "ws", Language: "go"}
	res, err := ce.Extract(ctx, opts)
	if err != nil {
		t.Fatalf("CompositeExtractor.Extract(go): %v", err)
	}
	if len(res.Entities) != 1 || res.Entities[0].FQN != "go.Foo" {
		t.Errorf("expected go.Foo entity, got %+v", res.Entities)
	}
}

// TestCompositeExtractor_MergeAll verifies that an empty Language merges all delegates.
func TestCompositeExtractor_MergeAll(t *testing.T) {
	ctx := context.Background()

	e1, _ := domainmap.NewCodeEntity("go.Foo", domainmap.EntityKindFunc, "Foo", "go", "foo.go", 1, "ws", "", nil)
	e2, _ := domainmap.NewCodeEntity("py.Bar", domainmap.EntityKindFunc, "Bar", "py", "bar.py", 1, "ws", "", nil)

	ce := domainmap.NewCompositeExtractor(map[string]domainmap.Extractor{
		"go": &fakeExtractor{result: domainmap.ExtractResult{Entities: []domainmap.CodeEntity{e1}}},
		"py": &fakeExtractor{result: domainmap.ExtractResult{Entities: []domainmap.CodeEntity{e2}}},
	})

	res, err := ce.Extract(ctx, domainmap.ExtractOptions{Root: ".", WorkspaceID: "ws"})
	if err != nil {
		t.Fatalf("CompositeExtractor.Extract (merge-all): %v", err)
	}
	if len(res.Entities) != 2 {
		t.Errorf("expected 2 merged entities, got %d", len(res.Entities))
	}
}

// TestCompositeExtractor_UnknownLanguageReturnsError ensures ErrUnsupportedLanguage with the supported list.
func TestCompositeExtractor_UnknownLanguageReturnsError(t *testing.T) {
	ctx := context.Background()

	ce := domainmap.NewCompositeExtractor(map[string]domainmap.Extractor{
		"go": &fakeExtractor{}, "java": &fakeExtractor{},
	})

	_, err := ce.Extract(ctx, domainmap.ExtractOptions{Language: "rust"})
	if !errors.Is(err, domainmap.ErrUnsupportedLanguage) {
		t.Fatalf("expected ErrUnsupportedLanguage, got %v", err)
	}
	if want := `domainmap: unsupported language: "rust"; supported languages: go, java`; err.Error() != want {
		t.Errorf("error text:\n got  %s\n want %s", err.Error(), want)
	}
}

// TestCompositeExtractor_NoDelegatesReturnsError ensures empty composite fails gracefully.
func TestCompositeExtractor_NoDelegatesReturnsError(t *testing.T) {
	ctx := context.Background()
	ce := domainmap.NewCompositeExtractor(nil)
	_, err := ce.Extract(ctx, domainmap.ExtractOptions{Root: "."})
	if !errors.Is(err, domainmap.ErrFederateNotSupported) {
		t.Errorf("expected ErrFederateNotSupported, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// Sentinel error identity
// ---------------------------------------------------------------------------

func TestSentinelErrors_AreDistinct(t *testing.T) {
	errs := []error{
		domainmap.ErrNotFound,
		domainmap.ErrDuplicateFQN,
		domainmap.ErrTypeCheckRequired,
		domainmap.ErrSnapshotTooLarge,
		domainmap.ErrFederateNotSupported,
		domainmap.ErrUnsupportedLanguage,
		domainmap.ErrEmptyFQN,
		domainmap.ErrInvalidRelationKind,
	}
	for i := 0; i < len(errs); i++ {
		for j := i + 1; j < len(errs); j++ {
			if errors.Is(errs[i], errs[j]) {
				t.Errorf("sentinel errors %d and %d are not distinct", i, j)
			}
		}
	}
}
