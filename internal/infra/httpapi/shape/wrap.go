package shape

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// Builder makes the receipt of a successful mutation from the request body and
// the full response body. On error it returns the receipt it could make.
type Builder func(r *http.Request, reqBody, fullBody []byte) (Receipt, error)

// ReadBackWarn is the fixed warn text of a receipt whose read-back failed. The
// error itself goes only to the log: it can hold repo or SQL detail.
const ReadBackWarn = "receipt read-back failed; the write succeeded"

// Mutation wraps a mutation handler with the format contract. format=full (the
// default) calls next unchanged; receipt and brief answer with build's Receipt.
func Mutation(next http.HandlerFunc, build Builder) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, httputil.MaxRequestBodyBytes))
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				httputil.WriteError(w, http.StatusRequestEntityTooLarge, "request body too large")
				return
			}
			httputil.WriteError(w, http.StatusBadRequest, "cannot read request body: "+err.Error())
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		format, err := ParseFormat(r, body)
		if err != nil {
			httputil.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		if format == FormatFull {
			next(w, r)
			return
		}
		rec := &recorder{header: http.Header{}, status: http.StatusOK}
		next(rec, r)
		if rec.status < 200 || rec.status >= 300 {
			rec.flushError(w)
			return
		}
		// The read-back is not in the write's transaction: a concurrent writer
		// can show in the receipt. The receipt is informational only.
		receipt, err := build(r, body, rec.body.Bytes())
		if err != nil {
			slog.WarnContext(r.Context(), "receipt read-back failed", "path", r.URL.Path, "err", err)
			receipt.OK = true
			receipt.Warn = ReadBackWarn
		}
		httputil.WriteJSON(w, rec.status, receipt)
	}
}

// recorder captures a handler's answer so the wrapper can reshape it. Like a
// real ResponseWriter, the first WriteHeader (or the first Write) fixes the status.
type recorder struct {
	header      http.Header
	status      int
	wroteHeader bool
	body        bytes.Buffer
}

func (r *recorder) Header() http.Header { return r.header }

func (r *recorder) Write(b []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	return r.body.Write(b)
}

func (r *recorder) WriteHeader(status int) {
	if r.wroteHeader {
		return
	}
	r.wroteHeader = true
	r.status = status
}

// flushError writes the recorded error with its shape kept and its text capped.
func (r *recorder) flushError(w http.ResponseWriter) {
	for k, v := range r.header {
		w.Header()[k] = v
	}
	w.WriteHeader(r.status)
	_, _ = w.Write(CapErrorBody(r.body.Bytes()))
}

// CapErrorBody cuts the text of a {"error": "..."} body to MaxErrorChars.
// Any other body is returned unchanged.
func CapErrorBody(raw []byte) []byte {
	var e map[string]json.RawMessage
	if json.Unmarshal(raw, &e) != nil {
		return raw
	}
	var msg string
	if json.Unmarshal(e["error"], &msg) != nil || len(msg) <= MaxErrorChars {
		return raw
	}
	cut, err := json.Marshal(CutText(msg, MaxErrorChars))
	if err != nil {
		return raw
	}
	e["error"] = cut
	out, err := json.Marshal(e)
	if err != nil {
		return raw
	}
	return append(out, '\n')
}
