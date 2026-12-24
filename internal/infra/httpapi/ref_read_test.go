package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/app/ref"
)

type fakeRefResolver struct {
	gotScope ref.Scope
	gotPage  ref.Page
	chunk    ref.Chunk
	err      error
}

func (f *fakeRefResolver) ResolvePage(_ context.Context, s ref.Scope, _ string, p ref.Page) (ref.Chunk, error) {
	f.gotScope, f.gotPage = s, p
	return f.chunk, f.err
}

func TestRefRead_StatusCodes(t *testing.T) {
	next := 120
	pathErr := errors.New("open /Users/someone/.ukar/artifacts/0123456789abcdef.txt: permission denied")
	sqlErr := errors.New(`ref: read card CD-1: pq: relation "cards" does not exist: SELECT id FROM cards WHERE workspace_id = 'OTHER-WS'`)
	cases := []struct {
		name     string
		body     string
		chunk    ref.Chunk
		err      error
		wantCode int
		wantBody string
	}{
		{"ok middle page", `{"ref":"ref:art:0123456789abcdef"}`, ref.Chunk{Text: "a\n", TotalLines: 300, NextOffset: &next}, nil, 200, `"next_offset":120`},
		{"ok last page null", `{"ref":"ref:art:0123456789abcdef","offset":240}`, ref.Chunk{Text: "z\n", TotalLines: 300}, nil, 200, `"next_offset":null`},
		{"bad ref", `{"ref":"nope"}`, ref.Chunk{}, fmt.Errorf("%w: x", ref.ErrBadRef), 400, "malformed"},
		{"negative offset", `{"ref":"ref:art:x","offset":-1}`, ref.Chunk{}, nil, 400, "offset"},
		{"bad json", `{`, ref.Chunk{}, nil, 400, ""},
		{"expired", `{"ref":"ref:art:0123456789abcdef"}`, ref.Chunk{}, fmt.Errorf("wrap /secret/path: %w", ref.ErrExpired), 404, "repeat the original call"},
		{"unknown", `{"ref":"ref:zzz:1"}`, ref.Chunk{}, fmt.Errorf("%w: kind", ref.ErrUnknownRef), 404, "unknown"},
		{"forbidden", `{"ref":"ref:art:0123456789abcdef"}`, ref.Chunk{}, ref.ErrForbidden, 403, "denied"},
		{"store unavailable", `{"ref":"ref:art:0123456789abcdef"}`, ref.Chunk{}, fmt.Errorf("%w: %w", ref.ErrUnavailable, pathErr), 503, "reference store unavailable"},
		{"os error", `{"ref":"ref:art:0123456789abcdef"}`, ref.Chunk{}, fmt.Errorf("artifact: read text: %w", pathErr), 500, "internal error"},
		{"postgres error", `{"ref":"ref:card:CD-1:criteria"}`, ref.Chunk{}, sqlErr, 500, "internal error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeRefResolver{chunk: tc.chunk, err: tc.err}
			var logs strings.Builder
			mux := http.NewServeMux()
			NewRefReadHandlers(f, "DEFAULT", slog.New(slog.NewTextHandler(&logs, nil))).Register(mux)
			req := httptest.NewRequest(http.MethodPost, "/tools/ref.read", strings.NewReader(tc.body))
			req.Header.Set("X-Ukar-Workspace", "WS")
			req.Header.Set("X-Ukar-Session-ID", "S1")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("code %d want %d body %s", rec.Code, tc.wantCode, rec.Body)
			}
			body := rec.Body.String()
			if !strings.Contains(body, tc.wantBody) {
				t.Fatalf("body %s lacks %q", body, tc.wantBody)
			}
			for _, leak := range []string{"/secret/path", "/Users", ".ukar", "SELECT", "pq:", "OTHER-WS", "permission denied"} {
				if strings.Contains(body, leak) {
					t.Fatalf("body leaks %q: %s", leak, body)
				}
			}
			if tc.wantCode >= 500 && !strings.Contains(logs.String(), "ref.read failed") {
				t.Fatalf("5xx detail not logged on the server: %q", logs.String())
			}
			reachedResolver := tc.err != nil || tc.wantCode == http.StatusOK
			if want := (ref.Scope{WorkspaceID: "WS", SessionID: "S1"}); reachedResolver && f.gotScope != want {
				t.Fatalf("scope %+v, want %+v from the headers", f.gotScope, want)
			}
		})
	}
}

func TestRefScopeFromRequest_WorkspaceOnlyWithoutSession(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/x", nil)
	r.Header.Set("X-Ukar-Workspace", "WS")
	if got := RefScopeFromRequest(r, "D"); got != (ref.Scope{WorkspaceID: "WS", WorkspaceOnly: true}) {
		t.Fatalf("no session header: %+v", got)
	}
	r.Header.Set("X-Ukar-Session-ID", "S1")
	if got := RefScopeFromRequest(r, "D"); got != (ref.Scope{WorkspaceID: "WS", SessionID: "S1"}) {
		t.Fatalf("with session header: %+v", got)
	}
}

func TestRefRead_ShapeAndScope(t *testing.T) {
	f := &fakeRefResolver{chunk: ref.Chunk{Text: "l1\n", TotalLines: 1}}
	mux := http.NewServeMux()
	NewRefReadHandlers(f, "DEFAULT", nil).Register(mux)
	req := httptest.NewRequest(http.MethodPost, "/tools/ref.read", strings.NewReader(`{"ref":"ref:card:CD-1:criteria"}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("code %d", rec.Code)
	}
	if f.gotScope != (ref.Scope{WorkspaceID: "DEFAULT", WorkspaceOnly: true}) || f.gotPage.Limit != ref.DefaultLimit {
		t.Fatalf("scope %+v page %+v", f.gotScope, f.gotPage)
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"ref", "total_lines", "offset", "char_offset", "limit", "text", "line_cut", "next_offset", "next_char"} {
		if _, ok := resp[k]; !ok {
			t.Fatalf("response lacks %q: %v", k, resp)
		}
	}
	if resp["limit"].(float64) != 120 || resp["next_offset"] != nil || resp["next_char"] != nil || resp["line_cut"] != false {
		t.Fatalf("resp %v", resp)
	}
}

func TestRefRead_LimitCapAndCharOffset(t *testing.T) {
	next, char := 7, 24000
	f := &fakeRefResolver{chunk: ref.Chunk{Text: "x" + ref.CutMarker, TotalLines: 9, NextOffset: &next, LineCut: true, NextChar: &char}}
	mux := http.NewServeMux()
	NewRefReadHandlers(f, "DEFAULT", nil).Register(mux)
	body := `{"ref":"ref:art:0123456789abcdef","offset":7,"char_offset":5,"limit":5000}`
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/ref.read", strings.NewReader(body)))
	var resp struct {
		Limit      int  `json:"limit"`
		CharOffset int  `json:"char_offset"`
		LineCut    bool `json:"line_cut"`
		NextOffset *int `json:"next_offset"`
		NextChar   *int `json:"next_char"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || rec.Code != 200 {
		t.Fatalf("code %d err %v body %s", rec.Code, err, rec.Body)
	}
	if want := (ref.Page{Offset: 7, CharOffset: 5, Limit: ref.MaxLimit}); f.gotPage != want {
		t.Fatalf("page %+v, want %+v", f.gotPage, want)
	}
	if resp.Limit != 400 || resp.CharOffset != 5 || !resp.LineCut || *resp.NextOffset != 7 || *resp.NextChar != 24000 {
		t.Fatalf("resp %+v", resp)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tools/ref.read",
		strings.NewReader(`{"ref":"ref:art:0123456789abcdef","char_offset":-2}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("negative char_offset code %d", rec.Code)
	}
}
