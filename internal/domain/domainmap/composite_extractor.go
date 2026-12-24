package domainmap

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// CompositeExtractor multiplexes extraction across per-language Extractor delegates (CD-DOMAINMAP-JAVA).
//   - A named language runs its delegate. An unknown name gives ErrUnsupportedLanguage with the supported list.
//   - No language runs every delegate in name order. The result is the union of the separate runs.
//   - A delegate error fails the whole run and names the language. No partial map is returned.
//   - No delegate at all gives ErrFederateNotSupported.
type CompositeExtractor struct {
	delegates map[string]Extractor
	languages []string
}

// NewCompositeExtractor builds a CompositeExtractor from a copy of the language-to-Extractor map.
func NewCompositeExtractor(delegates map[string]Extractor) *CompositeExtractor {
	m := make(map[string]Extractor, len(delegates))
	langs := make([]string, 0, len(delegates))
	for lang, ext := range delegates {
		m[lang] = ext
		langs = append(langs, lang)
	}
	sort.Strings(langs)
	return &CompositeExtractor{delegates: m, languages: langs}
}

// Languages returns the supported language names in sorted order.
func (c *CompositeExtractor) Languages() []string {
	return append([]string(nil), c.languages...)
}

// Extract implements Extractor. See the CompositeExtractor doc for the dispatch rules.
func (c *CompositeExtractor) Extract(ctx context.Context, opts ExtractOptions) (ExtractResult, error) {
	if len(c.delegates) == 0 {
		return ExtractResult{}, ErrFederateNotSupported
	}
	if opts.Language != "" {
		d, ok := c.delegates[opts.Language]
		if !ok {
			return ExtractResult{}, fmt.Errorf("%w: %q; supported languages: %s",
				ErrUnsupportedLanguage, opts.Language, strings.Join(c.languages, ", "))
		}
		return d.Extract(ctx, opts)
	}
	u := newResultUnion()
	for _, lang := range c.languages {
		res, err := c.delegates[lang].Extract(ctx, opts)
		if err != nil {
			return ExtractResult{}, fmt.Errorf("domainmap: %s extractor: %w", lang, err)
		}
		u.add(res)
	}
	return u.result, nil
}

// resultUnion merges results. The first entity of each FQN and the first relation of each edge win.
type resultUnion struct {
	result ExtractResult
	ents   map[string]struct{}
	rels   map[relationKey]struct{}
}

type relationKey struct {
	from, to string
	kind     RelationKind
}

func newResultUnion() *resultUnion {
	return &resultUnion{ents: map[string]struct{}{}, rels: map[relationKey]struct{}{}}
}

func (u *resultUnion) add(res ExtractResult) {
	for _, e := range res.Entities {
		if _, seen := u.ents[e.FQN]; !seen {
			u.ents[e.FQN] = struct{}{}
			u.result.Entities = append(u.result.Entities, e)
		}
	}
	for _, r := range res.Relations {
		k := relationKey{r.From, r.To, r.Kind}
		if _, seen := u.rels[k]; !seen {
			u.rels[k] = struct{}{}
			u.result.Relations = append(u.result.Relations, r)
		}
	}
}
