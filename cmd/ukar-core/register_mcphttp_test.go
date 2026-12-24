package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apppolicy "github.com/samuraisatoshi/ukar/internal/app/mcppolicy"
	domainpolicy "github.com/samuraisatoshi/ukar/internal/domain/mcppolicy"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	mcpcatalog "github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

func TestRegisterMCPHTTP_Smoke(t *testing.T) {
	cat, err := mcpcatalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	pol := apppolicy.NewService(apppolicy.Options{Setting: domainpolicy.SettingLean})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /tools/healthcheck", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("POST /tools/healthcheck", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	canon := func(_ context.Context, raw string) (string, bool) {
		if strings.EqualFold(raw, "ukar") {
			return "ukar", true
		}
		return "", false
	}
	registerMCPHTTP(coreDeps{}, mux, cat, pol, canon)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	post := func(path, sid, body string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if sid != "" {
			req.Header.Set("Mcp-Session-Id", sid)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// Unknown profile -> 404.
	r404 := post("/mcp/unknown", "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	_ = r404.Body.Close()
	if r404.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown profile = %d, want 404", r404.StatusCode)
	}

	// Initialize on /mcp/core.
	rInit := post("/mcp/core", "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	sid := rInit.Header.Get("Mcp-Session-Id")
	_ = rInit.Body.Close()
	if rInit.StatusCode != http.StatusOK || sid == "" {
		t.Fatalf("initialize = %d sid=%q", rInit.StatusCode, sid)
	}

	// tools/list returns 27 tools.
	rList := post("/mcp/core", sid, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	var listBody struct {
		Result struct {
			Tools []any `json:"tools"`
		} `json:"result"`
	}
	if err := json.NewDecoder(rList.Body).Decode(&listBody); err != nil {
		t.Fatal(err)
	}
	_ = rList.Body.Close()
	if len(listBody.Result.Tools) != 27 {
		t.Fatalf("core tools/list = %d, want 27", len(listBody.Result.Tools))
	}

	// tools/call healthcheck succeeds.
	rCall := post("/mcp/core", sid, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"healthcheck","arguments":{}}}`)
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(rCall.Body)
	_ = rCall.Body.Close()
	if rCall.StatusCode != http.StatusOK || !strings.Contains(buf.String(), `\"status\":\"ok\"`) {
		t.Fatalf("tools/call healthcheck = %d body=%s", rCall.StatusCode, buf.String())
	}

	// GET SSE stream responds with ready event.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	getReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/mcp/core", nil)
	getReq.Header.Set("Mcp-Session-Id", sid)
	rGet, err := http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	line, _ := bufio.NewReader(rGet.Body).ReadString('\n')
	_ = rGet.Body.Close()
	if !strings.Contains(line, "event: ready") {
		t.Fatalf("SSE line = %q, want event: ready", line)
	}

	// DELETE closes session.
	delReq, _ := http.NewRequest(http.MethodDelete, srv.URL+"/mcp/core", nil)
	delReq.Header.Set("Mcp-Session-Id", sid)
	delReq.Header.Set(httpapi.WorkspaceHeaderName, "ukar")
	rDel, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = rDel.Body.Close()
	if rDel.StatusCode != http.StatusOK {
		t.Fatalf("DELETE = %d, want 200", rDel.StatusCode)
	}
}
