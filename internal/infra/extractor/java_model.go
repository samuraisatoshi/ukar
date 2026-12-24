// Package extractor — java_model.go
// Shared Java model of CD-DOMAINMAP-JAVA. The tree-sitter parser (cgo) and the regex parser (nocgo) only fill
// javaFile; javaEmit builds every entity and relation, so both builds share one set of FQN and relation rules.
package extractor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var javaExts = map[string]bool{".java": true}

// javaOutputDirs are build output folders. Each is skipped only beside one of its build files, so a source
// package with the same name stays in the map.
var javaOutputDirs = map[string][]string{
	"target": {"pom.xml"},
	"build":  {"build.gradle", "build.gradle.kts"},
}

// javaLangTypes are the java.lang types that a file uses with no import.
var javaLangTypes = map[string]bool{
	"Object": true, "String": true, "Comparable": true, "Runnable": true, "Iterable": true, "AutoCloseable": true,
	"Cloneable": true, "Exception": true, "RuntimeException": true, "Throwable": true, "Error": true, "Record": true,
	"Enum": true, "Number": true, "Integer": true, "Long": true, "Boolean": true, "Double": true, "Thread": true,
}

// javaCall is one method invocation. receiver is "" or "this" for the own type, or a type name as written.
type javaCall struct{ receiver, name string }

type javaMethod struct {
	name          string
	line, endLine int
	calls         []javaCall
}

// javaType is one declared type. A nested type has the name Outer.Inner.
type javaType struct {
	name                string
	isInterface         bool
	line, endLine       int
	extends, implements []string
	methods             []javaMethod
}

// javaFile is what a parser reads from one .java file. imports keep their written form, with a .* suffix for a
// wildcard import and without the static keyword.
type javaFile struct {
	path    string
	pkg     string
	pkgLine int
	imports []string
	types   []javaType
}

// javaParse reads one file into the model.
type javaParse func(path string, src []byte) (javaFile, error)

// javaExtract walks root, parses each .java file and emits the shared result. withCalls is true only for the
// tree-sitter parser: the regex parser reads no calls.
func javaExtract(ctx context.Context, opts domainmap.ExtractOptions, label string, parse javaParse, withCalls bool) (domainmap.ExtractResult, error) {
	if _, err := os.Stat(opts.Root); err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("%s: root %s: %w", label, opts.Root, err)
	}
	acc := newJavaAcc(opts.WorkspaceID)
	err := walkJavaFiles(ctx, opts.Root, opts.IgnorePatterns, func(path string) error {
		src, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		f, err := parse(path, src)
		if err != nil {
			return err
		}
		javaEmit(f, opts.Root, withCalls, acc)
		return nil
	})
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("%s: %w", label, err)
	}
	return acc.result, nil
}

// walkJavaFiles calls fn for each .java file under root, in lexical order. It skips the shared default folders,
// except build and target, which javaSkipDir decides by their build file.
func walkJavaFiles(ctx context.Context, root string, ignore []string, fn func(path string) error) error {
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("walk %s: %w", path, err)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return fmt.Errorf("walk %s: %w", path, relErr)
		}
		rel = filepath.ToSlash(rel)
		ignored := len(ignore) > 0 && matchesIgnorePattern(rel, ignore)
		if d.IsDir() {
			if path != root && (ignored || javaSkipDir(filepath.Dir(path), d.Name())) {
				return filepath.SkipDir
			}
			return nil
		}
		if ignored || !javaExts[strings.ToLower(filepath.Ext(path))] {
			return nil
		}
		return fn(path)
	})
}

// javaSkipDir reports whether the folder name inside parent holds no Java source to map.
func javaSkipDir(parent, name string) bool {
	if markers, ok := javaOutputDirs[name]; ok {
		for _, m := range markers {
			if _, err := os.Stat(filepath.Join(parent, m)); err == nil {
				return true
			}
		}
		return false
	}
	return polySkippedDirs[name]
}

// javaScope resolves a type name as written to an FQN, by local types, then imports, then java.lang, then the
// own package. Relations are syntactic: no classpath is read.
type javaScope struct {
	pkg            string
	imports, local map[string]string
}

func newJavaScope(f javaFile) javaScope {
	s := javaScope{pkg: f.pkg, imports: map[string]string{}, local: map[string]string{}}
	for _, imp := range f.imports {
		if !strings.HasSuffix(imp, ".*") {
			s.imports[imp[strings.LastIndex(imp, ".")+1:]] = imp
		}
	}
	for _, t := range f.types {
		fqn := s.qualify(t.name)
		s.local[t.name] = fqn
		if i := strings.LastIndex(t.name, "."); i >= 0 {
			if _, taken := s.local[t.name[i+1:]]; !taken {
				s.local[t.name[i+1:]] = fqn
			}
		}
	}
	return s
}

func (s javaScope) qualify(name string) string {
	if s.pkg == "" {
		return name
	}
	return s.pkg + "." + name
}

func (s javaScope) resolve(written string) string {
	name := javaStripType(written)
	if name == "" {
		return ""
	}
	if fqn, ok := s.local[name]; ok {
		return fqn
	}
	head, rest, dotted := strings.Cut(name, ".")
	if fqn, ok := s.imports[head]; ok {
		if dotted {
			return fqn + "." + rest
		}
		return fqn
	}
	if dotted {
		if fqn, ok := s.local[head]; ok {
			return fqn + "." + rest
		}
		return name
	}
	if javaLangTypes[name] {
		return "java.lang." + name
	}
	return s.qualify(name)
}

// javaStripType removes type arguments, array brackets and spaces: "Map<K, V>[]" gives "Map".
func javaStripType(s string) string {
	if i := strings.IndexAny(s, "<["); i >= 0 {
		s = s[:i]
	}
	return strings.Join(strings.Fields(s), "")
}

// javaEmit adds the entities and relations of one file.
func javaEmit(f javaFile, root string, withCalls bool, acc *javaAcc) {
	scope := newJavaScope(f)
	pkgFQN := f.pkg
	if pkgFQN == "" {
		pkgFQN = moduleForFile(root, filepath.Dir(f.path))
	}
	acc.entity(pkgFQN, domainmap.EntityKindPackage, pkgFQN, pkgFQN, f.path, f.pkgLine, f.pkgLine)
	for _, imp := range f.imports {
		acc.relation(pkgFQN, strings.TrimSuffix(imp, ".*"), domainmap.RelationKindImports, domainmap.ConfidenceExtracted)
	}
	for _, t := range f.types {
		typeFQN := scope.qualify(t.name)
		kind := domainmap.EntityKindStruct
		if t.isInterface {
			kind = domainmap.EntityKindInterface
		}
		acc.entity(typeFQN, kind, t.name, pkgFQN, f.path, t.line, t.endLine)
		for _, x := range t.extends {
			acc.relation(typeFQN, scope.resolve(x), domainmap.RelationKindEmbeds, domainmap.ConfidenceExtracted)
		}
		for _, x := range t.implements {
			acc.relation(typeFQN, scope.resolve(x), domainmap.RelationKindImplements, domainmap.ConfidenceExtracted)
		}
		for _, m := range t.methods {
			mFQN := typeFQN + "." + m.name
			acc.entity(mFQN, domainmap.EntityKindMethod, m.name, pkgFQN, f.path, m.line, m.endLine)
			acc.relation(mFQN, typeFQN, domainmap.RelationKindReferences, domainmap.ConfidenceExtracted)
			if withCalls {
				for _, c := range m.calls {
					acc.relation(mFQN, javaCallee(scope, typeFQN, c), domainmap.RelationKindCalls, domainmap.ConfidenceInferred)
				}
			}
		}
	}
}

// javaCallee gives the FQN of a call target, or "" when the receiver is a variable or an expression.
func javaCallee(scope javaScope, ownFQN string, c javaCall) string {
	switch {
	case c.receiver == "" || c.receiver == "this":
		return ownFQN + "." + c.name
	case c.receiver[0] >= 'A' && c.receiver[0] <= 'Z':
		return scope.resolve(c.receiver) + "." + c.name
	default:
		return ""
	}
}

// javaAcc collects entities and relations, the first one of each FQN or edge wins.
type javaAcc struct {
	workspaceID string
	result      domainmap.ExtractResult
	seenEnts    map[string]struct{}
	seenRels    map[polyRelKey]struct{}
}

func newJavaAcc(workspaceID string) *javaAcc {
	return &javaAcc{workspaceID: workspaceID, seenEnts: map[string]struct{}{}, seenRels: map[polyRelKey]struct{}{}}
}

func (a *javaAcc) entity(fqn string, kind domainmap.EntityKind, name, pkg, file string, line, endLine int) {
	if _, seen := a.seenEnts[fqn]; seen || fqn == "" {
		return
	}
	e, err := domainmap.NewCodeEntity(fqn, kind, name, pkg, file, line, a.workspaceID, "", nil)
	if err != nil {
		return
	}
	e.EndLine = endLine
	a.seenEnts[fqn] = struct{}{}
	a.result.Entities = append(a.result.Entities, e)
}

func (a *javaAcc) relation(from, to string, kind domainmap.RelationKind, conf float32) {
	k := polyRelKey{from, to, kind}
	if _, seen := a.seenRels[k]; seen || from == "" || to == "" || from == to {
		return
	}
	rel, err := domainmap.NewRelation(from, to, kind, conf, nil)
	if err != nil {
		return
	}
	rel.WorkspaceID = a.workspaceID
	a.seenRels[k] = struct{}{}
	a.result.Relations = append(a.result.Relations, rel)
}
