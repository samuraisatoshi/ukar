//go:build cgo

// Package extractor — kotlin_facts.go: what one Kotlin file contributes before cross-file resolution.
// Design: vault 12-Scope-Docs/CD-DOMAINMAP-KOTLIN-CALL-TARGET-FQN.md.
package extractor

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// ktImportFact is one import header: the path as written, an optional alias
// and whether it is a star import.
type ktImportFact struct {
	Path  string
	Alias string
	Star  bool
}

// ktClassFact is a class, interface or object declared in a file.
type ktClassFact struct {
	FQN  string // entity name: file module + "." + simple name
	Name string
}

// ktSuperFact is one supertype reference of a class.
type ktSuperFact struct {
	From string // class entity FQN
	Type string // type name as written, generics and nullability removed
	Ctor bool   // a constructor invocation (a superclass); otherwise an interface
}

// ktRecvKind says how the receiver of a call was found in the surrounding code.
type ktRecvKind int

const (
	ktRecvNone    ktRecvKind = iota // bare call: foo()
	ktRecvThis                      // this.foo()
	ktRecvTyped                     // a declared name whose type is known (RecvType)
	ktRecvUnknown                   // a declared name whose type cannot be read
	ktRecvFree                      // a name not declared in scope: a class or object, or inherited
	ktRecvOpaque                    // an expression that is not read: chains, call results
)

// ktCallSite is one call waiting to be named against the whole root.
type ktCallSite struct {
	Caller   string // enclosing function entity FQN
	Class    string // enclosing class entity FQN, "" for top-level code
	Kind     ktRecvKind
	Recv     string // receiver as written
	RecvType string // declared type name when Kind is ktRecvTyped
	Method   string // the called name
	Written  string // the call as written, kept when it cannot be resolved
}

// ktFileFacts is everything one file contributes to its extraction root.
type ktFileFacts struct {
	Path     string
	Mod      string // file path without extension: the module id entities are named under
	Pkg      string
	Imports  []ktImportFact
	Classes  []ktClassFact
	Funcs    []string                       // simple names of top-level functions
	Members  map[string]map[string]struct{} // class FQN → member function names
	Supers   []ktSuperFact
	Calls    []ktCallSite
	Entities map[string]domainmap.CodeEntity
	Direct   []domainmap.Relation // relations that need no cross-file resolution
}

func (f *ktFileFacts) addMember(class, name string) {
	if f.Members[class] == nil {
		f.Members[class] = make(map[string]struct{})
	}
	f.Members[class][name] = struct{}{}
}

func (f *ktFileFacts) hasFunc(name string) bool {
	for _, n := range f.Funcs {
		if n == name {
			return true
		}
	}
	return false
}

// importFor returns the explicit import that brings name into scope.
func (f *ktFileFacts) importFor(name string) (ktImportFact, bool) {
	for _, imp := range f.Imports {
		if imp.Star {
			continue
		}
		if imp.Alias == name || (imp.Alias == "" && ktLastSegment(imp.Path) == name) {
			return imp, true
		}
	}
	return ktImportFact{}, false
}

// ktDotted joins a package and a name; the default package has no prefix.
func ktDotted(pkg, name string) string {
	if pkg == "" {
		return name
	}
	return pkg + "." + name
}

func ktLastSegment(path string) string {
	return path[strings.LastIndexByte(path, '.')+1:]
}

// ktIsUpper reports whether s starts with an upper-case letter, the Kotlin
// convention for class and object names.
func ktIsUpper(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsUpper(r)
}
