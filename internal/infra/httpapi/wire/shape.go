package wire

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"unicode/utf8"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// CutRunes cuts s to at most max runes and appends a marker with the cut size.
// It cuts by runes, never inside a UTF-8 sequence.
func CutRunes(s string, max int) (string, bool) {
	n := utf8.RuneCountInString(s)
	if n <= max {
		return s, false
	}
	if max < 0 {
		max = 0
	}
	cut := 0
	for i := range s {
		if cut == max {
			return s[:i] + fmt.Sprintf("…[+%d chars]", n-max), true
		}
		cut++
	}
	return s, false
}

// Size returns the canonical JSON length of v in characters (bytes of UTF-8).
func Size(v any) int {
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	return len(b)
}

// FileRef builds the reference of a line range in a file.
func FileRef(path string, from, to int) string {
	return "ref:file:" + path + "#L" + strconv.Itoa(from) + "-" + strconv.Itoa(to)
}

var fileRefRe = regexp.MustCompile(`^ref:file:(.+)#L(\d+)-(\d+)$`)

// ParseFileRef splits a ref:file:<path>#L<a>-<b> reference.
func ParseFileRef(ref string) (path string, from, to int, err error) {
	m := fileRefRe.FindStringSubmatch(ref)
	if m == nil {
		return "", 0, 0, fmt.Errorf("ref %q is not a file ref: want ref:file:<path>#L<a>-<b>", ref)
	}
	from, _ = strconv.Atoi(m[2])
	to, _ = strconv.Atoi(m[3])
	if from < 1 || to < from {
		return "", 0, 0, fmt.Errorf("ref %q has an invalid line range", ref)
	}
	return m[1], from, to, nil
}

// Write sends v as JSON, projected to the top-level keys in fields when given.
// Use it only for brief and receipt answers: full answers keep httputil.WriteJSON.
func Write(w http.ResponseWriter, status int, v any, fields []string) {
	if len(fields) == 0 {
		httputil.WriteJSON(w, status, v)
		return
	}
	raw, err := json.Marshal(v)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "wire: encode answer: "+err.Error())
		return
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var all map[string]any
	if err := dec.Decode(&all); err != nil {
		httputil.WriteJSON(w, status, v)
		return
	}
	kept := make(map[string]any, len(fields))
	for _, f := range fields {
		if val, ok := all[f]; ok {
			kept[f] = val
		}
	}
	httputil.WriteJSON(w, status, kept)
}

// Unchanged is the answer to a read whose if_hash matches the current bytes.
type Unchanged struct {
	Unchanged bool   `json:"unchanged"`
	Hash      string `json:"hash"`
}
