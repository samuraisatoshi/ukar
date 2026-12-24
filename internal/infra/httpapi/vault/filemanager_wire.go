package vaulthttp

// Wire contract v1 shapes for the file tools (CD-UKAR-RECEIPT-REFERENCE-CONTRACT):
// brief reads, brief searches and mutation receipts. Full keeps the legacy bytes.

import (
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/filemanager"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/wire"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// wireFormat resolves the requested format or writes a 400 and returns false.
func wireFormat(w http.ResponseWriter, o wire.Opts) (wire.Format, bool) {
	f, err := o.Resolve()
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	return f, true
}

// displayPath is the short path used in briefs, receipts and refs: relative to
// the primary root when the file is inside it, else the path as sent.
func displayPath(roots []string, abs, sent string) string {
	if !filepath.IsAbs(sent) || len(roots) == 0 {
		return sent
	}
	bases := []string{roots[0]}
	if real, err := filepath.EvalSymlinks(roots[0]); err == nil && real != roots[0] {
		bases = append(bases, real)
	}
	for _, base := range bases {
		for _, p := range []string{sent, abs} {
			if rel, err := filepath.Rel(base, p); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
				return filepath.ToSlash(rel)
			}
		}
	}
	return sent
}

// fileBrief is the brief file_read answer: plain lines, a range and the hash.
type fileBrief struct {
	Path  string `json:"path"`
	Hash  string `json:"hash"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	Total int    `json:"total"`
	Text  string `json:"text"`
	Next  int    `json:"next,omitempty"` // first line of the next page; absent on the last page
}

func buildFileBrief(path, hash string, lines []string, o wire.Opts, offset, limit int) fileBrief {
	total := len(lines)
	if limit < 1 || limit > wire.ReadLines {
		limit = wire.ReadLines
	}
	start := offset
	if start < 1 {
		start = 1
	}
	if start > total {
		start = total
	}
	b := fileBrief{Path: path, Hash: hash, Start: start, End: start - 1, Total: total, Next: total + 1} // Next reserves its width in the budget
	room := o.Budget() - wire.Size(b)
	b.Text, b.End = wire.PackLines(lines[start-1:], start, o.Numbered, room, limit)
	b.Next = 0
	if b.End < total {
		b.Next = b.End + 1
	}
	return b
}

// sectionBrief is the brief file_read-section answer.
type sectionBrief struct {
	Path       string `json:"path"`
	Hash       string `json:"hash"`
	Start      int    `json:"start"`
	End        int    `json:"end"`
	SectionEnd int    `json:"section_end"`
	Text       string `json:"text"`
}

func buildSectionBrief(path, hash string, res filemanager.FileReadSectionResult, o wire.Opts) sectionBrief {
	b := sectionBrief{Path: path, Hash: hash, Start: res.StartLine, End: res.StartLine - 1, SectionEnd: res.EndLine}
	room := o.Budget() - wire.Size(b)
	lines := strings.Split(res.Content, "\n")
	b.Text, b.End = wire.PackLines(lines, res.StartLine, o.Numbered, room, wire.ReadLines)
	return b
}

// searchHit is one brief file_search hit: a ref and the match line.
type searchHit struct {
	Ref  string `json:"ref"`
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

type searchBrief struct {
	Hits  []searchHit `json:"hits"`
	Total int         `json:"total"`
	Hash  string      `json:"hash"`
	Next  *string     `json:"next"`
}

// buildSearchBrief pages matches from offset: at most SearchCap hits and the budget.
// The next cursor is bound to hash, so an edit between pages is detected.
func buildSearchBrief(path, hash string, res filemanager.FileSearchResult, ctxLines, offset int, o wire.Opts) searchBrief {
	total := len(res.Matches)
	b := searchBrief{Hits: []searchHit{}, Total: total, Hash: hash}
	if offset > total {
		offset = total
	}
	next := offset
	for _, m := range res.Matches[offset:] {
		if len(b.Hits) == wire.SearchCap {
			break
		}
		from := m.LineNumber - ctxLines
		if from < 1 {
			from = 1
		}
		to := from + len(m.Context) - 1
		if to < m.LineNumber {
			to = m.LineNumber
		}
		text, _ := wire.CutRunes(m.Line, wire.HitLineChars)
		hit := searchHit{Ref: wire.FileRef(path, from, to), Path: path, Line: m.LineNumber, Text: text}
		b.Hits = append(b.Hits, hit)
		if len(b.Hits) > 1 && wire.Size(b)+40 > o.Budget() {
			b.Hits = b.Hits[:len(b.Hits)-1]
			break
		}
		next++
	}
	b.Next = wire.NextCursor(next, total, hash)
	return b
}

// editReceipt is the receipt of a content mutation: no path, no content.
// Null counts and hash with receipt_partial mean the write is done but the read-back failed.
type editReceipt struct {
	OK             bool    `json:"ok"`
	LinesDelta     *int    `json:"lines_delta"`
	TotalLines     *int    `json:"total_lines"`
	Hash           *string `json:"hash"`
	ReceiptPartial bool    `json:"receipt_partial,omitempty"`
	DiffPreview    string  `json:"diff_preview,omitempty"`
}

type deleteReceipt struct {
	OK      bool `json:"ok"`
	Deleted bool `json:"deleted"`
}

type moveReceipt struct {
	OK             bool    `json:"ok"`
	Hash           *string `json:"hash"`
	ReceiptPartial bool    `json:"receipt_partial,omitempty"`
}

// fp returns the post-write fingerprint reader (a test seam), default filemanager.Fingerprint.
func (h *FileManagerWriteHandlers) fp() func(string) (string, int, error) {
	if h.fingerprint != nil {
		return h.fingerprint
	}
	return filemanager.Fingerprint
}

// preLines counts the lines before a mutation: 0 when the file is absent, nil
// when unknown. Full format skips the read.
func (h *FileManagerWriteHandlers) preLines(f wire.Format, abs string) *int {
	if f == wire.FormatFull {
		return nil
	}
	if _, n, err := h.fp()(abs); err == nil {
		return &n
	}
	if _, err := os.Stat(abs); os.IsNotExist(err) {
		zero := 0
		return &zero
	}
	return nil
}

// diffPreviewOf extracts the diff preview of results that carry one.
func diffPreviewOf(v any) string {
	switch r := v.(type) {
	case filemanager.FileEditLinesResult:
		return r.DiffPreview
	case filemanager.FileEditSymbolResult:
		return r.DiffPreview
	}
	return ""
}

// knownDelta is the lines delta the write itself reported, if any.
func knownDelta(v any) *int {
	switch r := v.(type) {
	case filemanager.FileEditLinesResult:
		return &r.LinesDelta
	case filemanager.FileEditSymbolResult:
		return &r.LinesDelta
	}
	return nil
}

// respondMutation writes the legacy result in full format, else the receipt read
// from the bytes after the write. A failed read-back never turns a done write into an error.
func (h *FileManagerWriteHandlers) respondMutation(w http.ResponseWriter, _ *http.Request, status int,
	f wire.Format, o wire.Opts, abs, _ string, pre *int, legacy any) {
	if f == wire.FormatFull {
		httputil.WriteJSON(w, status, legacy)
		return
	}
	rc := editReceipt{OK: true}
	hash, total, err := h.fp()(abs)
	if err != nil {
		slog.Warn("file write applied; receipt read-back failed", "path", abs, "err", err)
		rc.LinesDelta, rc.ReceiptPartial = knownDelta(legacy), true
	} else {
		rc.Hash, rc.TotalLines = &hash, &total
		if rc.LinesDelta = knownDelta(legacy); rc.LinesDelta == nil && pre != nil {
			d := total - *pre
			rc.LinesDelta = &d
		}
	}
	if o.Preview {
		rc.DiffPreview = diffPreviewOf(legacy)
	}
	wire.Write(w, status, rc, o.Fields)
}
