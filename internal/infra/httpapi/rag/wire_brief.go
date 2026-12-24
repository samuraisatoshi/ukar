package raghttp

// Wire contract v1 brief shapes for the search tools (CD-UKAR-RECEIPT-REFERENCE-CONTRACT):
// a hit is a reference plus one short line. Full keeps the legacy bytes.

import (
	"net/http"
	"regexp"
	"strconv"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/app/ref"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/wire"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ragHit is one brief search hit.
type ragHit struct {
	Ref   string  `json:"ref,omitempty"`
	Title string  `json:"title,omitempty"`
	FQN   string  `json:"fqn,omitempty"`
	Score float32 `json:"score"`
	Text  string  `json:"text"`
}

// ragBrief holds the hits that fit the budget and the total number found.
type ragBrief struct {
	Hits  []ragHit `json:"hits"`
	Total int      `json:"total"`
}

// wireFormat resolves the requested format or writes a 400 and returns false.
func wireFormat(w http.ResponseWriter, o wire.Opts) (wire.Format, bool) {
	f, err := o.Resolve()
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	return f, true
}

// briefK is the top_k of a brief search: default RAGDefaultTopK, at most SearchCap.
func briefK(k int) int {
	if k <= 0 {
		return wire.RAGDefaultTopK
	}
	if k > wire.SearchCap {
		return wire.SearchCap
	}
	return k
}

// packHits keeps whole hits while the answer fits the budget; the first hit always stays.
func packHits(hits []ragHit, o wire.Opts) ragBrief {
	b := ragBrief{Hits: []ragHit{}, Total: len(hits)}
	for _, h := range hits {
		if len(b.Hits) == wire.SearchCap {
			break
		}
		b.Hits = append(b.Hits, h)
		if len(b.Hits) > 1 && wire.Size(b) > o.Budget() {
			b.Hits = b.Hits[:len(b.Hits)-1]
			break
		}
	}
	return b
}

func cutText(s string) string {
	c, _ := wire.CutRunes(s, wire.HitTextChars)
	return c
}

// oracleTitle names an oracle chunk from its guide metadata (title, tool_name).
func oracleTitle(c domrag.Chunk) string {
	title, tool := c.Metadata["title"], c.Metadata["tool_name"]
	switch {
	case title != "" && tool != "":
		return title + " / " + tool
	case title != "":
		return title
	case tool != "":
		return tool
	}
	return c.DocID
}

func oracleBrief(results []domrag.Result, o wire.Opts) ragBrief {
	hits := make([]ragHit, 0, len(results))
	for _, r := range results {
		hits = append(hits, ragHit{Ref: ref.Format("oracle", r.Chunk.ID), Title: oracleTitle(r.Chunk), Score: r.Score, Text: cutText(r.Chunk.Text)})
	}
	return packHits(hits, o)
}

var contentFileLineRe = regexp.MustCompile(`\(file: ([^,()]+), line: (\d+)\)`)

// dmSearchBrief builds hits from domainmap rag-search results. The corpus row has
// no file column: a ref is set only when the content carries its file and line.
func dmSearchBrief(results []domainmap.DomainMapSearchResult, o wire.Opts) ragBrief {
	hits := make([]ragHit, 0, len(results))
	for _, r := range results {
		h := ragHit{FQN: r.EntityID, Score: r.Score, Text: cutText(r.Content)}
		if m := contentFileLineRe.FindStringSubmatch(r.Content); m != nil {
			if line, err := strconv.Atoi(m[2]); err == nil && line > 0 {
				h.Ref = wire.FileRef(m[1], line, line)
			}
		}
		hits = append(hits, h)
	}
	return packHits(hits, o)
}

// dmQueryBrief builds hits from domainmap query results (entity file and span).
func dmQueryBrief(results []dmapp.ScoredEntity, o wire.Opts) ragBrief {
	hits := make([]ragHit, 0, len(results))
	for _, se := range results {
		e := se.Entity
		h := ragHit{FQN: e.FQN, Score: se.Score, Text: cutText(string(e.Kind) + " " + e.Name + " (" + e.Package + ")")}
		if e.File != "" && e.Line > 0 {
			end := e.EndLine
			if end < e.Line {
				end = e.Line
			}
			h.Ref = wire.FileRef(e.File, e.Line, end)
		}
		hits = append(hits, h)
	}
	return packHits(hits, o)
}
