//go:build cgo

// Package extractor — kotlin_resolve_index.go: symbol table of a Kotlin root, never guessing.
// Design: vault 12-Scope-Docs/CD-DOMAINMAP-KOTLIN-CALL-TARGET-FQN.md.
package extractor

import "strings"

// ktClassRef is a class declaration together with the file that holds it.
type ktClassRef struct {
	ktClassFact
	file *ktFileFacts
}

// ktIndex is what every file of a root declares.
type ktIndex struct {
	classes map[string][]*ktClassRef       // dotted package + name → declarations
	byFQN   map[string]*ktClassRef         // class entity FQN → declaration
	funcs   map[string][]string            // dotted package + name → top-level function entity FQNs
	members map[string]map[string]struct{} // class entity FQN → member function names
	supers  map[string][]ktSuperFact       // class entity FQN → supertypes
}

func newKtIndex(files []*ktFileFacts) *ktIndex {
	ix := &ktIndex{
		classes: make(map[string][]*ktClassRef),
		byFQN:   make(map[string]*ktClassRef),
		funcs:   make(map[string][]string),
		members: make(map[string]map[string]struct{}),
		supers:  make(map[string][]ktSuperFact),
	}
	for _, f := range files {
		for _, c := range f.Classes {
			ref := &ktClassRef{ktClassFact: c, file: f}
			key := ktDotted(f.Pkg, c.Name)
			ix.classes[key] = append(ix.classes[key], ref)
			ix.byFQN[c.FQN] = ref
		}
		for _, name := range f.Funcs {
			key := ktDotted(f.Pkg, name)
			ix.funcs[key] = append(ix.funcs[key], f.Mod+"."+name)
		}
		for class, names := range f.Members {
			if ix.members[class] == nil {
				ix.members[class] = make(map[string]struct{})
			}
			for n := range names {
				ix.members[class][n] = struct{}{}
			}
		}
		for _, s := range f.Supers {
			ix.supers[s.From] = append(ix.supers[s.From], s)
		}
	}
	return ix
}

// ktTypeRes is the outcome of naming a type.
type ktTypeRes struct {
	cls       *ktClassRef // declared in the root
	external  string      // imported from outside the root: the import path
	ambiguous bool        // two declarations match
}

func (ix *ktIndex) pick(refs []*ktClassRef) ktTypeRes {
	switch len(refs) {
	case 0:
		return ktTypeRes{}
	case 1:
		return ktTypeRes{cls: refs[0]}
	}
	return ktTypeRes{ambiguous: true}
}

// resolveType names a type seen from file f: qualified name, explicit import,
// same package (same file included), then star imports.
func (ix *ktIndex) resolveType(f *ktFileFacts, name string) ktTypeRes {
	if name == "" {
		return ktTypeRes{}
	}
	if strings.Contains(name, ".") {
		return ix.pick(ix.classes[name])
	}
	if imp, ok := f.importFor(name); ok {
		if res := ix.pick(ix.classes[imp.Path]); res.cls != nil || res.ambiguous {
			return res
		}
		return ktTypeRes{external: imp.Path}
	}
	if res := ix.pick(ix.classes[ktDotted(f.Pkg, name)]); res.cls != nil || res.ambiguous {
		return res
	}
	var starred []*ktClassRef
	for _, imp := range f.Imports {
		if imp.Star {
			starred = append(starred, ix.classes[ktDotted(imp.Path, name)]...)
		}
	}
	return ix.pick(starred)
}

// memberOf finds member name in cls or in a supertype declared in the root;
// the class's own member wins and two different supertype matches are ambiguous.
func (ix *ktIndex) memberOf(cls *ktClassRef, name string) (string, bool) {
	found := map[string]struct{}{}
	ix.collectMember(cls, name, map[string]bool{}, 0, found)
	if len(found) != 1 {
		return "", false
	}
	for entity := range found {
		return entity, true
	}
	return "", false
}

const ktMaxSuperDepth = 12

func (ix *ktIndex) collectMember(cls *ktClassRef, name string, seen map[string]bool, depth int, found map[string]struct{}) {
	if seen[cls.FQN] || depth > ktMaxSuperDepth {
		return
	}
	seen[cls.FQN] = true
	if _, ok := ix.members[cls.FQN][name]; ok {
		found[cls.FQN+"."+name] = struct{}{}
		return
	}
	for _, s := range ix.supers[cls.FQN] {
		if res := ix.resolveType(cls.file, s.Type); res.cls != nil {
			ix.collectMember(res.cls, name, seen, depth+1, found)
		}
	}
}
