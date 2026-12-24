package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/app/artifact"
	"github.com/samuraisatoshi/ukar/internal/app/ref"
	"github.com/samuraisatoshi/ukar/internal/infra/artifactfs"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// refMux wires ref.put and ref.read over a real file store in a temp directory.
func refMux(t *testing.T, opt artifact.Options) (*http.ServeMux, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "artifacts")
	blobs, err := artifactfs.New(root, quiet)
	if err != nil {
		t.Fatal(err)
	}
	store, err := artifact.NewStore(blobs, opt)
	if err != nil {
		t.Fatal(err)
	}
	reg := ref.NewRegistry()
	reg.Register(store)
	mux := http.NewServeMux()
	NewRefReadHandlers(reg, "DEFAULT", quiet).Register(mux)
	NewRefPutHandlers(store, "DEFAULT", quiet).Register(mux)
	return mux, root
}

func call(mux http.Handler, path, ws, session string, body io.Reader) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, body)
	if ws != "" {
		req.Header.Set("X-Ukar-Workspace", ws)
	}
	if session != "" {
		req.Header.Set("X-Ukar-Session-ID", session)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func putBody(text string) io.Reader {
	b, _ := json.Marshal(refPutReq{Text: text, Kind: "tool-result"})
	return strings.NewReader(string(b))
}

func storedFiles(t *testing.T, root string) int {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func TestRefPut_ThenReadReturnsTheSameText(t *testing.T) {
	mux, _ := refMux(t, artifact.Options{})
	var b strings.Builder
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&b, "line %04d saída ✓\n", i)
	}
	b.WriteString("last line without newline")
	text := b.String()
	rec := call(mux, "/tools/ref.put", "WS", "S1", putBody(text))
	var put refPutResp
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &put) != nil {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	if !strings.HasPrefix(put.Ref, "ref:art:") || put.Size != len(text) || put.Lines != 1001 {
		t.Fatalf("put answer %+v", put)
	}
	var got strings.Builder
	for offset := 0; ; {
		body := fmt.Sprintf(`{"ref":%q,"offset":%d,"limit":400}`, put.Ref, offset)
		rec := call(mux, "/tools/ref.read", "WS", "S1", strings.NewReader(body))
		var page refReadResp
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &page) != nil {
			t.Fatalf("read at %d: %d %s", offset, rec.Code, rec.Body)
		}
		got.WriteString(page.Text)
		if page.NextOffset == nil {
			break
		}
		offset = *page.NextOffset
	}
	if got.String() != text {
		t.Fatalf("read back %d bytes, want %d", got.Len(), len(text))
	}
	other := call(mux, "/tools/ref.read", "OTHER", "S1", strings.NewReader(fmt.Sprintf(`{"ref":%q}`, put.Ref)))
	if other.Code != http.StatusForbidden {
		t.Fatalf("another workspace read: %d %s", other.Code, other.Body)
	}
}

func TestRefPut_SizeLimits(t *testing.T) {
	cases := []struct {
		name     string
		body     func() io.Reader
		wantCode int
		wantFile bool
	}{
		{"text of exactly 8 MiB is accepted", func() io.Reader { return putBody(strings.Repeat("a", 8<<20)) }, http.StatusOK, true},
		{"text of 8 MiB + 1 byte", func() io.Reader { return putBody(strings.Repeat("a", 8<<20+1)) }, http.StatusRequestEntityTooLarge, false},
		{"body over the reader cap", func() io.Reader {
			return strings.NewReader(`{"text":"` + strings.Repeat("b", refPutBodyCap+1) + `"}`)
		}, http.StatusRequestEntityTooLarge, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mux, root := refMux(t, artifact.Options{})
			rec := call(mux, "/tools/ref.put", "WS", "S1", tc.body())
			if rec.Code != tc.wantCode {
				t.Fatalf("code %d want %d: %.200s", rec.Code, tc.wantCode, rec.Body)
			}
			if tc.wantCode == http.StatusRequestEntityTooLarge && !strings.Contains(rec.Body.String(), "max 8 MB") {
				t.Fatalf("413 text not clear: %s", rec.Body)
			}
			if n := storedFiles(t, root); (n > 0) != tc.wantFile {
				t.Fatalf("stored files = %d, want stored=%v", n, tc.wantFile)
			}
		})
	}
}

func TestRefPut_Errors(t *testing.T) {
	leak := errors.New("mkdir /Users/someone/.ukar/artifacts: permission denied")
	unavailable := http.NewServeMux()
	NewRefPutHandlers(artifact.Unavailable(leak), "DEFAULT", quiet).Register(unavailable)
	small, _ := refMux(t, artifact.Options{WorkspaceShare: 10})
	normal, root := refMux(t, artifact.Options{})
	cases := []struct {
		name     string
		mux      http.Handler
		body     string
		wantCode int
		wantBody string
	}{
		{"empty text", normal, `{"text":"","kind":"x"}`, http.StatusBadRequest, "text is required"},
		{"missing text", normal, `{"kind":"x"}`, http.StatusBadRequest, "text is required"},
		{"bad json", normal, `{`, http.StatusBadRequest, "invalid JSON body"},
		{"kind too long", normal, `{"text":"x","kind":"` + strings.Repeat("k", 65) + `"}`, http.StatusBadRequest, "kind"},
		{"store unavailable", unavailable, `{"text":"x"}`, http.StatusServiceUnavailable, "reference store unavailable"},
		{"workspace share full", small, `{"text":"0123456789AB"}`, http.StatusInsufficientStorage, "reference store full"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := call(tc.mux, "/tools/ref.put", "WS", "S1", strings.NewReader(tc.body))
			body := rec.Body.String()
			if rec.Code != tc.wantCode || !strings.Contains(body, tc.wantBody) {
				t.Fatalf("code %d body %s, want %d %q", rec.Code, body, tc.wantCode, tc.wantBody)
			}
			for _, bad := range []string{"/Users", ".ukar", "permission denied", "orphan"} {
				if strings.Contains(body, bad) {
					t.Fatalf("body leaks %q: %s", bad, body)
				}
			}
		})
	}
	if n := storedFiles(t, root); n != 0 {
		t.Fatalf("refused puts stored %d files", n)
	}
}

func TestRefPut_NoSessionHeaderIsWorkspaceOnly(t *testing.T) {
	mux, _ := refMux(t, artifact.Options{})
	rec := call(mux, "/tools/ref.put", "WS", "", putBody("shared\n"))
	var put refPutResp
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &put) != nil {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	read := call(mux, "/tools/ref.read", "WS", "S9", strings.NewReader(fmt.Sprintf(`{"ref":%q}`, put.Ref)))
	if read.Code != http.StatusOK || !strings.Contains(read.Body.String(), "shared") {
		t.Fatalf("another session of the workspace: %d %s", read.Code, read.Body)
	}
}
