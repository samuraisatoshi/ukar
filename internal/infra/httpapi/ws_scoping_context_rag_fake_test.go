package httpapi_test

// fakeContextRAGSvc — extracted from ws_scoping_test.go (CD-711 Fix 3) into
// its own file to keep ws_scoping_test.go under the 550-line limit.

import (
	"context"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

type fakeContextRAGSvc struct {
	results []domrag.Result
}

func (f *fakeContextRAGSvc) Index(_ context.Context, _ ...domrag.Document) error       { return nil }
func (f *fakeContextRAGSvc) IndexChunks(_ context.Context, _ ...domrag.Chunk) error    { return nil }
func (f *fakeContextRAGSvc) IndexOracle(_ context.Context, _ ...domrag.Document) error { return nil }
func (f *fakeContextRAGSvc) SearchOracle(_ context.Context, _ string, _ int) ([]domrag.Result, error) {
	return nil, nil
}
func (f *fakeContextRAGSvc) Search(_ context.Context, _ string, _ int) ([]domrag.Result, error) {
	return f.results, nil
}
func (f *fakeContextRAGSvc) IndexVault(_ context.Context, _ string, _ ...domrag.Document) error {
	return nil
}
func (f *fakeContextRAGSvc) SearchVault(_ context.Context, _, _ string, _ int) ([]domrag.Result, error) {
	return nil, nil
}
func (f *fakeContextRAGSvc) SearchByFile(_ context.Context, _, _, _ string, _ int) ([]domrag.Result, time.Time, bool, error) {
	return nil, time.Time{}, false, nil
}

func (f *fakeContextRAGSvc) IndexContract(_ context.Context, _ string, _ ...domrag.Document) error {
	return nil
}
func (f *fakeContextRAGSvc) SearchContract(_ context.Context, _, _ string, _ int, _ string) ([]domrag.Result, error) {
	return nil, nil
}
