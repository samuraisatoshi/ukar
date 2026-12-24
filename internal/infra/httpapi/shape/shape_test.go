package shape

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestParseFormat(t *testing.T) {
	cases := []struct {
		name, query, body string
		want              Format
		wantErr           bool
	}{
		{"absent is full", "", `{"id":"x"}`, FormatFull, false},
		{"empty body is full", "", ``, FormatFull, false},
		{"null is full", "", `{"format":null}`, FormatFull, false},
		{"body receipt", "", `{"format":"receipt"}`, FormatReceipt, false},
		{"body brief", "", `{"format":"brief"}`, FormatBrief, false},
		{"body full", "", `{"format":"full"}`, FormatFull, false},
		{"query receipt", "receipt", `{}`, FormatReceipt, false},
		{"body wins over query", "brief", `{"format":"receipt"}`, FormatReceipt, false},
		{"unknown value", "", `{"format":"xml"}`, "", true},
		{"unknown query", "xml", `{}`, "", true},
		{"not a string", "", `{"format":1}`, "", true},
		{"array body falls back to query", "brief", `[1]`, FormatBrief, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/tools/x?format="+c.query, nil)
			got, err := ParseFormat(r, []byte(c.body))
			if c.wantErr {
				if !errors.Is(err, ErrUnknownFormat) {
					t.Fatalf("err=%v, want ErrUnknownFormat", err)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

func TestFromString_ErrorDoesNotEchoALongValue(t *testing.T) {
	_, err := FromString(strings.Repeat("z", 5000))
	if err == nil || len(err.Error()) > 200 {
		t.Fatalf("error too long or missing: %d", len(err.Error()))
	}
}

func TestRev(t *testing.T) {
	type obj struct {
		B   string            `json:"b"`
		A   int               `json:"a"`
		At  time.Time         `json:"at"`
		Map map[string]string `json:"map"`
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	one, err := Rev(obj{B: "x", A: 1, At: at, Map: map[string]string{"k": "v", "j": "w"}})
	if err != nil || len(one) != 12 {
		t.Fatalf("rev=%q err=%v", one, err)
	}
	same, _ := Rev(map[string]any{"a": 1, "map": map[string]string{"j": "w", "k": "v"}, "at": at, "b": "x"})
	if same != one {
		t.Fatalf("key order changed the rev: %s vs %s", one, same)
	}
	other, _ := Rev(obj{B: "x", A: 2, At: at, Map: map[string]string{"k": "v", "j": "w"}})
	if other == one {
		t.Fatal("a content change must change the rev")
	}
	if _, err := Rev(func() {}); err == nil {
		t.Fatal("an unmarshalable value must return an error")
	}
}

func TestCutText(t *testing.T) {
	if CutText("short", 10) != "short" {
		t.Fatal("short text must stay")
	}
	long := strings.Repeat("é", 2000)
	cut := CutText(long, MaxErrorChars)
	if n := utf8.RuneCountInString(cut); n > MaxErrorChars || !strings.Contains(cut, "[cut ") {
		t.Fatalf("cut is %d runes or has no marker", n)
	}
}

func TestCapErrorBody(t *testing.T) {
	long, _ := json.Marshal(map[string]string{"error": strings.Repeat("x", 5000)})
	var out map[string]string
	if err := json.Unmarshal(CapErrorBody(long), &out); err != nil {
		t.Fatalf("capped body is not JSON: %v", err)
	}
	if n := utf8.RuneCountInString(out["error"]); n > MaxErrorChars || len(out) != 1 {
		t.Fatalf("error is %d chars, keys %d", n, len(out))
	}
	short := []byte(`{"error":"nope"}` + "\n")
	if !bytes.Equal(CapErrorBody(short), short) {
		t.Fatal("a short error must pass unchanged")
	}
	if !bytes.Equal(CapErrorBody([]byte("plain")), []byte("plain")) {
		t.Fatal("a non-JSON body must pass unchanged")
	}
}

func TestPaginate(t *testing.T) {
	rows := make([]string, 30)
	for i := range rows {
		rows[i] = Row("ID", "s", strings.Repeat("t", 200))
	}
	p, err := Paginate(rows, 0, "")
	if err != nil || p.Total != 30 || len(p.Rows) != DefaultLimit || p.NextCursor != "25" {
		t.Fatalf("first page %+v %v", p, err)
	}
	if p, err = Paginate(rows, 0, "25"); err != nil || len(p.Rows) != 5 || p.NextCursor != "" {
		t.Fatalf("last page %+v %v", p, err)
	}
	if p, _ = Paginate(rows, 1000, ""); len(p.Rows) != 30 {
		t.Fatalf("limit over max must still page: %d", len(p.Rows))
	}
	for _, bad := range []string{"x", "-1", "31"} {
		if _, err := Paginate(rows, 0, bad); !errors.Is(err, ErrBadCursor) {
			t.Fatalf("cursor %q: err=%v", bad, err)
		}
	}
	if n := utf8.RuneCountInString(strings.SplitN(rows[0], "|", 3)[2]); n != TitleChars {
		t.Fatalf("title is %d chars, want %d", n, TitleChars)
	}
	if got := Row("A", "b", "x|y\nz"); got != "A|b|x/y z" {
		t.Fatalf("row flattening = %q", got)
	}
}

// echoHandler is a stand-in mutation: it echoes the body like the old tools did.
func echoHandler(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if status >= 400 {
			_ = json.NewEncoder(w).Encode(map[string]string{"error": strings.Repeat("e", 3000)})
			return
		}
		_, _ = w.Write(b)
	}
}

func okBuilder(_ *http.Request, _, _ []byte) (Receipt, error) {
	return Receipt{OK: true, ID: "X-1", Status: "done", Rev: "abcdef012345"}, nil
}

func serve(h http.HandlerFunc, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h(w, httptest.NewRequest(http.MethodPost, "/tools/x", strings.NewReader(body)))
	return w
}

func TestMutation(t *testing.T) {
	h := Mutation(echoHandler(http.StatusOK), okBuilder)
	body := `{"id":"X-1","payload":"ECHO"}`
	if w := serve(h, body); w.Body.String() != body {
		t.Fatalf("full must pass the handler output unchanged: %s", w.Body.String())
	}
	w := serve(h, `{"id":"X-1","payload":"ECHO","format":"receipt"}`)
	if strings.TrimSpace(w.Body.String()) != `{"ok":true,"id":"X-1","status":"done","rev":"abcdef012345"}` {
		t.Fatalf("receipt = %s", w.Body.String())
	}
	if w = serve(h, `{"format":"nope"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown format status=%d", w.Code)
	}
	w = serve(Mutation(echoHandler(http.StatusUnprocessableEntity), okBuilder), `{"format":"receipt"}`)
	var e map[string]string
	if w.Code != http.StatusUnprocessableEntity || json.Unmarshal(w.Body.Bytes(), &e) != nil || utf8.RuneCountInString(e["error"]) > MaxErrorChars {
		t.Fatalf("error not kept and capped: %d %s", w.Code, w.Body.String())
	}
	failing := func(_ *http.Request, _, _ []byte) (Receipt, error) {
		return Receipt{ID: "X-1"}, errors.New("pgx: SELECT * FROM cards: store down")
	}
	w = serve(Mutation(echoHandler(http.StatusOK), failing), `{"format":"receipt"}`)
	var rc Receipt
	_ = json.Unmarshal(w.Body.Bytes(), &rc)
	if !rc.OK || rc.ID != "X-1" || rc.Warn != ReadBackWarn || strings.Contains(w.Body.String(), "pgx") || strings.Contains(w.Body.String(), "SELECT") {
		t.Fatalf("read-back failure receipt leaks or lacks the fixed warn: %s", w.Body.String())
	}
}

// statusHandler calls WriteHeader twice; a real ResponseWriter keeps the first.
func statusHandler(first int, writeFirst bool) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if writeFirst {
			_, _ = w.Write([]byte(`{"id":"X-1"}`))
		} else {
			w.WriteHeader(first)
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"id":"X-1"}`))
	}
}

func TestRecorder_FirstWriteHeaderWins(t *testing.T) {
	for _, c := range []struct {
		name       string
		first      int
		writeFirst bool
		want       int
	}{
		{"first WriteHeader", http.StatusCreated, false, http.StatusCreated},
		{"Write implies 200", 0, true, http.StatusOK},
	} {
		real := httptest.NewRecorder()
		statusHandler(c.first, c.writeFirst)(real, httptest.NewRequest(http.MethodPost, "/", nil))
		w := serve(Mutation(statusHandler(c.first, c.writeFirst), okBuilder), `{"format":"receipt"}`)
		if real.Code != c.want || w.Code != c.want {
			t.Fatalf("%s: real=%d wrapped=%d want %d", c.name, real.Code, w.Code, c.want)
		}
	}
}
