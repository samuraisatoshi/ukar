package tlcrs

import (
	"bytes"
	"strings"
	"sync"

	"github.com/samuraisatoshi/ukar/internal/domain/formalspec"
)

const lineCap = 4096

// tail keeps the last max bytes of the output and notes the success line.
type tail struct {
	mu      sync.Mutex
	max     int
	buf     []byte
	line    []byte
	success bool
}

func newTail(max int) *tail { return &tail{max: max} }

// Write implements io.Writer. It never fails.
func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.scan(p)
	t.buf = append(t.buf, p...)
	if len(t.buf) > 2*t.max {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-t.max:]...)
	}
	return len(p), nil
}

// scan checks each full line. Only a line that equals the success line counts.
func (t *tail) scan(p []byte) {
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			t.line = appendCapped(t.line, p)
			return
		}
		t.line = appendCapped(t.line, p[:i])
		if string(bytes.TrimSpace(t.line)) == formalspec.SuccessLine {
			t.success = true
		}
		t.line = t.line[:0]
		p = p[i+1:]
	}
}

func appendCapped(dst, src []byte) []byte {
	if room := lineCap - len(dst); room > 0 {
		if len(src) > room {
			src = src[:room]
		}
		return append(dst, src...)
	}
	return dst
}

// String returns the last max bytes as valid UTF-8.
func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.buf
	if len(b) > t.max {
		b = b[len(b)-t.max:]
	}
	return strings.ToValidUTF8(string(b), "�")
}

// Success reports whether the output had the success line on a line of its own.
func (t *tail) Success() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.success
}
