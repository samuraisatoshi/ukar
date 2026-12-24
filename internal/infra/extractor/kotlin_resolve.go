//go:build cgo

// Package extractor — kotlin_resolve.go: names every call, supertype and import against the whole root.
// Design: vault 12-Scope-Docs/CD-DOMAINMAP-KOTLIN-CALL-TARGET-FQN.md.
package extractor

import (
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

type ktOutcome int

const (
	ktResolved   ktOutcome = iota // a declaration in the root
	ktExternal                    // an imported name from outside the root
	ktUnresolved                  // kept as written
)

// ktStats counts how the calls of a root were named.
type ktStats struct {
	Files, Calls, Resolved, External, Unresolved int
}

// ktResolve turns the facts of every file of a root into entities and relations.
func ktResolve(files []*ktFileFacts, workspaceID string) (domainmap.ExtractResult, ktStats) {
	ix := newKtIndex(files)
	b := &ktBuilder{workspaceID: workspaceID, entities: map[string]domainmap.CodeEntity{}, seen: map[polyRelKey]struct{}{}}
	stats := ktStats{Files: len(files)}

	for _, f := range files {
		for _, fqn := range f.sortedEntityFQNs() {
			b.entity(f.Entities[fqn])
		}
		for _, r := range f.Direct {
			b.rel(r.From, r.To, r.Kind, r.Confidence)
		}
		for _, imp := range f.Imports {
			b.rel(f.Mod, ix.importTarget(imp), domainmap.RelationKindImports, domainmap.ConfidenceExtracted)
		}
		for _, s := range f.Supers {
			to, conf := ix.superTarget(f, s)
			kind := domainmap.RelationKindImplements
			if s.Ctor {
				kind = domainmap.RelationKindEmbeds
			}
			b.rel(s.From, to, kind, conf)
		}
		for _, c := range f.Calls {
			to, out := ix.resolveCall(f, c)
			stats.Calls++
			conf := domainmap.ConfidenceInferred
			switch out {
			case ktResolved:
				stats.Resolved++
			case ktExternal:
				stats.External++
			default:
				stats.Unresolved++
				conf = domainmap.ConfidenceAmbiguous
			}
			if to != c.Caller {
				b.rel(c.Caller, to, domainmap.RelationKindCalls, conf)
			}
		}
	}
	return b.result(), stats
}

// ktBuilder collects entities and relations, first one wins, and drops the
// entities no relation touches (as the extractor always did).
type ktBuilder struct {
	workspaceID string
	entities    map[string]domainmap.CodeEntity
	order       []string
	rels        []domainmap.Relation
	seen        map[polyRelKey]struct{}
}

func (b *ktBuilder) entity(e domainmap.CodeEntity) {
	if _, ok := b.entities[e.FQN]; ok {
		return
	}
	b.entities[e.FQN] = e
	b.order = append(b.order, e.FQN)
}

func (b *ktBuilder) rel(from, to string, kind domainmap.RelationKind, conf float32) {
	if from == "" || to == "" {
		return
	}
	k := polyRelKey{from, to, kind}
	if _, ok := b.seen[k]; ok {
		return
	}
	b.seen[k] = struct{}{}
	rel, err := domainmap.NewRelation(from, to, kind, conf, nil)
	if err != nil {
		return
	}
	rel.WorkspaceID = b.workspaceID
	b.rels = append(b.rels, rel)
}

func (b *ktBuilder) result() domainmap.ExtractResult {
	connected := make(map[string]struct{}, len(b.rels)*2)
	for _, r := range b.rels {
		connected[r.From] = struct{}{}
		connected[r.To] = struct{}{}
	}
	var ents []domainmap.CodeEntity
	for _, fqn := range b.order {
		if _, ok := connected[fqn]; ok {
			ents = append(ents, b.entities[fqn])
		}
	}
	return domainmap.ExtractResult{Entities: ents, Relations: b.rels}
}

// importTarget points a project import at its declaration; imports of code
// outside the root, and star imports, stay as written.
func (ix *ktIndex) importTarget(imp ktImportFact) string {
	if imp.Star {
		return imp.Path
	}
	if res := ix.pick(ix.classes[imp.Path]); res.cls != nil {
		return res.cls.FQN
	}
	if fs := ix.funcs[imp.Path]; len(fs) == 1 {
		return fs[0]
	}
	return imp.Path
}

// superTarget names a supertype: its declaration, the import it came from, or
// the name as written.
func (ix *ktIndex) superTarget(f *ktFileFacts, s ktSuperFact) (string, float32) {
	res := ix.resolveType(f, s.Type)
	switch {
	case res.cls != nil:
		return res.cls.FQN, domainmap.ConfidenceExtracted
	case res.external != "":
		return res.external, domainmap.ConfidenceExtracted
	}
	return s.Type, domainmap.ConfidenceAmbiguous
}

// resolveCall names the target of one call site.
func (ix *ktIndex) resolveCall(f *ktFileFacts, c ktCallSite) (string, ktOutcome) {
	switch c.Kind {
	case ktRecvNone:
		return ix.resolveBare(f, c)
	case ktRecvThis:
		if cls := ix.byFQN[c.Class]; cls != nil {
			return ix.memberCall(cls, c)
		}
	case ktRecvTyped:
		return ix.onType(f, c, c.RecvType)
	case ktRecvFree:
		if ktIsUpper(c.Recv) {
			return ix.onType(f, c, c.Recv)
		}
	}
	return c.Written, ktUnresolved
}

func (ix *ktIndex) onType(f *ktFileFacts, c ktCallSite, typeName string) (string, ktOutcome) {
	res := ix.resolveType(f, typeName)
	switch {
	case res.cls != nil:
		return ix.memberCall(res.cls, c)
	case res.external != "":
		return res.external + "." + c.Method, ktExternal
	}
	return c.Written, ktUnresolved
}

func (ix *ktIndex) memberCall(cls *ktClassRef, c ktCallSite) (string, ktOutcome) {
	if entity, ok := ix.memberOf(cls, c.Method); ok {
		return entity, ktResolved
	}
	return c.Written, ktUnresolved
}

// resolveBare names a call without a receiver: enclosing class member, same-file function,
// import, same package or star import, and last a constructor.
func (ix *ktIndex) resolveBare(f *ktFileFacts, c ktCallSite) (string, ktOutcome) {
	name := c.Method
	if cls := ix.byFQN[c.Class]; cls != nil {
		if entity, ok := ix.memberOf(cls, name); ok {
			return entity, ktResolved
		}
	}
	if f.hasFunc(name) {
		return f.Mod + "." + name, ktResolved
	}
	if imp, ok := f.importFor(name); ok {
		return ix.importedCall(imp, name)
	}
	if fs := ix.funcs[ktDotted(f.Pkg, name)]; len(fs) > 0 {
		return ktOnlyOne(fs, name)
	}
	var starred []string
	for _, imp := range f.Imports {
		if imp.Star {
			starred = append(starred, ix.funcs[ktDotted(imp.Path, name)]...)
		}
	}
	if len(starred) > 0 {
		return ktOnlyOne(starred, name)
	}
	if res := ix.resolveType(f, name); res.cls != nil {
		return res.cls.FQN, ktResolved
	}
	return c.Written, ktUnresolved
}

func (ix *ktIndex) importedCall(imp ktImportFact, name string) (string, ktOutcome) {
	if fs := ix.funcs[imp.Path]; len(fs) > 0 {
		return ktOnlyOne(fs, name)
	}
	res := ix.pick(ix.classes[imp.Path])
	switch {
	case res.cls != nil:
		return res.cls.FQN, ktResolved
	case res.ambiguous:
		return name, ktUnresolved
	}
	return imp.Path, ktExternal
}

// ktOnlyOne accepts a function only when exactly one declaration matches.
func ktOnlyOne(entities []string, written string) (string, ktOutcome) {
	if len(entities) == 1 {
		return entities[0], ktResolved
	}
	return written, ktUnresolved
}
