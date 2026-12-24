package vaulthttp

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/filemanager"
)

// spyRAGSyncer records calls to IndexPath and DeletePath for test assertions.
type spyRAGSyncer struct {
	indexed []string
	deleted []string
}

func (s *spyRAGSyncer) IndexPath(absPath string)  { s.indexed = append(s.indexed, absPath) }
func (s *spyRAGSyncer) DeletePath(absPath string) { s.deleted = append(s.deleted, absPath) }

var _ filemanager.RAGSyncer = (*spyRAGSyncer)(nil)

func TestRAGSync_IndexPath_After200(t *testing.T) {
	spy := &spyRAGSyncer{}
	called := make(chan struct{}, 1)

	wrapped := withRAGSync(
		func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) },
		spy,
		func(syncer filemanager.RAGSyncer, body []byte) {
			syncer.IndexPath("/base/foo.go")
			called <- struct{}{}
		},
	)

	req := httptest.NewRequest(http.MethodPost, "/tools/file.edit-lines", bytes.NewBufferString(`{"path":"foo.go"}`))
	rr := httptest.NewRecorder()
	wrapped(rr, req)

	<-called
	if len(spy.indexed) != 1 || spy.indexed[0] != "/base/foo.go" {
		t.Fatalf("expected IndexPath(/base/foo.go), got %v", spy.indexed)
	}
}

func TestRAGSync_NoSync_After400(t *testing.T) {
	spy := &spyRAGSyncer{}
	fired := false

	wrapped := withRAGSync(
		func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadRequest) },
		spy,
		func(syncer filemanager.RAGSyncer, body []byte) { fired = true },
	)

	req := httptest.NewRequest(http.MethodPost, "/tools/file.edit-lines", bytes.NewBufferString(`{"path":"foo.go"}`))
	rr := httptest.NewRecorder()
	wrapped(rr, req)

	if fired {
		t.Fatal("syncFn must not be called after a 4xx response")
	}
}

func TestRAGSync_NoSync_After500(t *testing.T) {
	spy := &spyRAGSyncer{}
	fired := false

	wrapped := withRAGSync(
		func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		spy,
		func(syncer filemanager.RAGSyncer, body []byte) { fired = true },
	)

	req := httptest.NewRequest(http.MethodPost, "/tools/file.edit-lines", bytes.NewBufferString(`{"path":"foo.go"}`))
	rr := httptest.NewRecorder()
	wrapped(rr, req)

	if fired {
		t.Fatal("syncFn must not be called after a 5xx response")
	}
	_ = spy
}

func TestSyncDelete_CallsDeletePath(t *testing.T) {
	spy := &spyRAGSyncer{}
	fn := syncDelete("/base")
	fn(spy, []byte(`{"path":"dir/file.go"}`))

	if len(spy.deleted) != 1 {
		t.Fatalf("expected 1 DeletePath call, got %d", len(spy.deleted))
	}
	if spy.deleted[0] != "/base/dir/file.go" {
		t.Fatalf("unexpected path: %s", spy.deleted[0])
	}
	if len(spy.indexed) != 0 {
		t.Fatalf("IndexPath must not be called for delete, got %v", spy.indexed)
	}
}

func TestSyncMove_CallsDeleteAndIndex(t *testing.T) {
	spy := &spyRAGSyncer{}
	fn := syncMove("/base")
	fn(spy, []byte(`{"from":"old/file.go","to":"new/file.go"}`))

	if len(spy.deleted) != 1 || spy.deleted[0] != "/base/old/file.go" {
		t.Fatalf("expected DeletePath(/base/old/file.go), got %v", spy.deleted)
	}
	if len(spy.indexed) != 1 || spy.indexed[0] != "/base/new/file.go" {
		t.Fatalf("expected IndexPath(/base/new/file.go), got %v", spy.indexed)
	}
}

func TestSyncIndex_CallsIndexPath(t *testing.T) {
	spy := &spyRAGSyncer{}
	fn := syncIndex("/workspace")
	fn(spy, []byte(`{"path":"internal/foo.go"}`))

	if len(spy.indexed) != 1 || spy.indexed[0] != "/workspace/internal/foo.go" {
		t.Fatalf("expected IndexPath(/workspace/internal/foo.go), got %v", spy.indexed)
	}
}

func TestSyncFilePath_CallsIndexPath(t *testing.T) {
	spy := &spyRAGSyncer{}
	fn := syncFilePath("/workspace")
	fn(spy, []byte(`{"file_path":"config.yaml","key":"foo","value":"bar"}`))

	if len(spy.indexed) != 1 || spy.indexed[0] != "/workspace/config.yaml" {
		t.Fatalf("expected IndexPath(/workspace/config.yaml), got %v", spy.indexed)
	}
}

func TestWithRAGSync_BodyRestoredForHandler(t *testing.T) {
	readBody := ""
	done := make(chan struct{}, 1)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		buf.ReadFrom(r.Body)
		readBody = buf.String()
		w.WriteHeader(http.StatusOK)
	})

	spy := &spyRAGSyncer{}
	wrapped := withRAGSync(handler, spy, func(_ filemanager.RAGSyncer, _ []byte) {
		done <- struct{}{}
	})

	payload := `{"path":"test.go"}`
	req := httptest.NewRequest(http.MethodPost, "/tools/file.edit-lines", bytes.NewBufferString(payload))
	rr := httptest.NewRecorder()
	wrapped(rr, req)

	<-done
	if readBody != payload {
		t.Fatalf("handler received wrong body: %q", readBody)
	}
}
