// Package extractor provides the GoExtractor, an implementation of the
// domainmap.Extractor port that analyses Go source trees using
// golang.org/x/tools/go/packages.
//
// Two analysis modes are supported:
//   - ExtractModeSyntax (default): AST-level; fast, tolerates partial codebases.
//   - ExtractModeTypeCheck: full type-check; emits implements and calls edges.
//
// Wire GoExtractor into a domainmap.CompositeExtractor under the key "go".
package extractor

import (
	"context"
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"golang.org/x/tools/go/packages"
)

// Language is the key used when registering GoExtractor in a CompositeExtractor.
const Language = "go"

// goKnownBinDirs lists directories where the Go toolchain is commonly installed
// beyond the process PATH. Probed by init() when 'go' is not found in PATH.
var goKnownBinDirs = []string{
	"/usr/local/go/bin",
	"/usr/local/bin",
	"/opt/homebrew/opt/go/bin",
	"/opt/homebrew/bin",
	filepath.Join(os.Getenv("HOME"), "go", "bin"),
	filepath.Join(os.Getenv("HOME"), ".local", "bin"),
}

// init patches the process PATH (once, at startup) so that exec.Command("go",…)
// — called inside packages.Load — can find the Go toolchain even when the
// service is launched without a full shell PATH (launchd, systemd, containers).
// If 'go' is already in PATH this is a no-op; otherwise the first confirmed
// directory from goKnownBinDirs is prepended.
func init() {
	if _, err := exec.LookPath("go"); err == nil {
		return // already reachable
	}
	sep := string(os.PathListSeparator)
	for _, dir := range goKnownBinDirs {
		if fi, err := os.Stat(filepath.Join(dir, "go")); err == nil && !fi.IsDir() {
			current := os.Getenv("PATH")
			if current != "" {
				os.Setenv("PATH", dir+sep+current)
			} else {
				os.Setenv("PATH", dir)
			}
			return
		}
	}
}

// compile-time assertion: GoExtractor must implement domainmap.Extractor.
var _ domainmap.Extractor = (*GoExtractor)(nil)

// GoExtractor implements domainmap.Extractor for Go source code. It is safe
// for concurrent use; each Extract call operates on independent state.
type GoExtractor struct{}

// NewGoExtractor returns a ready-to-use GoExtractor.
func NewGoExtractor() *GoExtractor { return &GoExtractor{} }

// Extract implements domainmap.Extractor.
//
// It loads packages rooted at opts.Root (using "./..." as the pattern),
// performs syntax or type-check analysis depending on opts.Mode, and returns
// the discovered entities and relations tagged with opts.WorkspaceID.
//
// Context cancellation is respected between the packages.Load call and result
// assembly. In type-check mode, any load errors are surfaced as a wrapped
// error (never panics).
func (e *GoExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	mode := opts.Mode
	if mode == "" {
		mode = domainmap.ExtractModeSyntax
	}

	cfg := loadConfig(ctx, opts.Root, mode)

	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return domainmap.ExtractResult{}, fmt.Errorf("go extractor: packages.Load: %w", err)
	}

	if ctx.Err() != nil {
		return domainmap.ExtractResult{}, ctx.Err()
	}

	// In type-check mode, load errors prevent accurate analysis.
	if mode == domainmap.ExtractModeTypeCheck {
		for _, pkg := range pkgs {
			for _, pe := range pkg.Errors {
				if pe.Kind == packages.TypeError || pe.Kind == packages.ParseError {
					return domainmap.ExtractResult{}, fmt.Errorf(
						"go extractor: package %s has errors (type_check mode): %s", pkg.PkgPath, pe.Msg)
				}
			}
		}
	}

	r := &run{
		opts:     opts,
		mode:     mode,
		pkgFQNs:  make(map[string]string),
		seenEnts: make(map[string]struct{}),
		seenRels: make(map[relKey]struct{}),
	}
	if err := r.process(pkgs); err != nil {
		return domainmap.ExtractResult{}, err
	}
	return r.result, nil
}

// loadConfig builds the packages.Config used to load the target repo.
//
// BuildFlags forces -mod=mod so packages.Load ignores the target repo's
// vendor/ directory and resolves dependencies via go.mod + the module cache.
// Without it, a Go repo in vendor mode with a stale vendor/modules.txt fails
// with "inconsistent vendoring" (CD-727). Outside vendor mode -mod=mod is
// already the default, so non-vendored repos are unaffected. This mirrors the
// `go build -mod=mod` that ukar-core itself builds with.
func loadConfig(ctx context.Context, root string, mode domainmap.ExtractMode) *packages.Config {
	return &packages.Config{
		Context:    ctx,
		Dir:        root,
		Mode:       resolveLoadMode(mode),
		Tests:      false,
		Fset:       token.NewFileSet(),
		BuildFlags: []string{"-mod=mod"},
	}
}

// resolveLoadMode maps an ExtractMode to the packages.LoadMode bitmask.
func resolveLoadMode(mode domainmap.ExtractMode) packages.LoadMode {
	base := packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedImports
	if mode == domainmap.ExtractModeTypeCheck {
		return base | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedDeps
	}
	return base
}

// ---------------------------------------------------------------------------
// run — per-extraction mutable state
// ---------------------------------------------------------------------------

// relKey deduplicates directed edges.
type relKey struct {
	from, to string
	kind     domainmap.RelationKind
}

// run holds all mutable state for a single Extract invocation.
type run struct {
	opts     domainmap.ExtractOptions
	mode     domainmap.ExtractMode
	result   domainmap.ExtractResult
	pkgFQNs  map[string]string // pkgPath → package entity FQN
	seenEnts map[string]struct{}
	seenRels map[relKey]struct{}
}

// addEntity appends e to the result, silently deduplicating by FQN.
func (r *run) addEntity(e domainmap.CodeEntity) {
	if _, seen := r.seenEnts[e.FQN]; seen {
		return
	}
	r.seenEnts[e.FQN] = struct{}{}
	r.result.Entities = append(r.result.Entities, e)
}

// addRelation constructs and appends a relation, deduplicating by (from,to,kind).
func (r *run) addRelation(from, to string, kind domainmap.RelationKind, conf float32) error {
	return r.addRelationWithMetadata(from, to, kind, conf, nil)
}

// addRelationWithMetadata is addRelation with explicit Relation.Metadata.
// Used by typecheck_pass.go to mark an "implements" edge as genuinely
// type-checker-verified (domainmap.MetadataKeyVerifiedBy =
// domainmap.VerifiedByTypeCheck) — a signal Confidence alone cannot carry,
// since several tree-sitter/regex extractors ALSO emit
// domainmap.ConfidenceExtracted (1.0) for the SAME RelationKind from syntax
// alone, with no type-checker ever confirming it (CD-DOMAINMAP-SCOPE-
// OVERLAP-RESIDUALS round-2 review Critical).
func (r *run) addRelationWithMetadata(from, to string, kind domainmap.RelationKind, conf float32, metadata map[string]string) error {
	if from == "" || to == "" {
		return nil
	}
	k := relKey{from, to, kind}
	if _, seen := r.seenRels[k]; seen {
		return nil
	}
	r.seenRels[k] = struct{}{}
	rel, err := domainmap.NewRelation(from, to, kind, conf, metadata)
	if err != nil {
		return fmt.Errorf("go extractor: %w", err)
	}
	r.result.Relations = append(r.result.Relations, rel)
	return nil
}

// ---------------------------------------------------------------------------
// Main processing pipeline
// ---------------------------------------------------------------------------

func (r *run) process(pkgs []*packages.Package) error {
	// Pass 1: emit package entities.
	for _, pkg := range pkgs {
		if pkg.PkgPath == "" {
			continue
		}
		fqn := pkg.PkgPath
		r.pkgFQNs[pkg.PkgPath] = fqn
		// The package folder is the file of the entity, so the scope cover owns it (CD-DOMAINMAP-INVARIANTS T08).
		ent, err := domainmap.NewCodeEntity(
			fqn, domainmap.EntityKindPackage,
			pkg.Name, pkg.PkgPath, pkg.Dir, 0,
			r.opts.WorkspaceID, "", nil,
		)
		if err != nil {
			return fmt.Errorf("go extractor: package entity %s: %w", fqn, err)
		}
		r.addEntity(ent)
	}

	// Pass 2: emit imports relations (package → package).
	for _, pkg := range pkgs {
		if pkg.PkgPath == "" {
			continue
		}
		from := pkg.PkgPath
		for _, imp := range pkg.Imports {
			if imp.PkgPath == "" {
				continue
			}
			if err := r.addRelation(from, imp.PkgPath, domainmap.RelationKindImports, 0.8); err != nil {
				return err
			}
		}
	}

	// Pass 3: emit declarations (entities) and cheap relations (embeds).
	for _, pkg := range pkgs {
		if err := r.processSyntax(pkg); err != nil {
			return err
		}
	}

	// Pass 4 (type_check mode only): implements + calls.
	if r.mode == domainmap.ExtractModeTypeCheck {
		if err := r.processTypeCheck(pkgs); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Syntax pass
// ---------------------------------------------------------------------------

func (r *run) processSyntax(pkg *packages.Package) error {
	fset := pkg.Fset
	for _, file := range pkg.Syntax {
		fileName := fileNameFromFset(fset, file)
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if err := r.emitFunc(pkg, d, fileName, fset); err != nil {
					return err
				}
			case *ast.GenDecl:
				if err := r.emitGenDecl(pkg, d, fileName, fset); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (r *run) emitFunc(pkg *packages.Package, fd *ast.FuncDecl, fileName string, fset *token.FileSet) error {
	if fd.Name == nil {
		return nil
	}
	name := fd.Name.Name
	line := posLine(fset, fd.Pos())
	endLine := posLine(fset, fd.End())

	var fqn string
	var kind domainmap.EntityKind
	if fd.Recv != nil && len(fd.Recv.List) > 0 {
		recv := recvTypeName(fd.Recv.List[0].Type)
		fqn = pkg.PkgPath + "." + recv + "." + name
		kind = domainmap.EntityKindMethod
	} else {
		fqn = pkg.PkgPath + "." + name
		kind = domainmap.EntityKindFunc
	}

	ent, err := domainmap.NewCodeEntity(fqn, kind, name, pkg.PkgPath, fileName, line, r.opts.WorkspaceID, "", nil)
	if err != nil {
		return fmt.Errorf("go extractor: func entity %s: %w", fqn, err)
	}
	ent.EndLine = endLine
	r.addEntity(ent)
	return nil
}

func (r *run) emitGenDecl(pkg *packages.Package, gd *ast.GenDecl, fileName string, fset *token.FileSet) error {
	for _, spec := range gd.Specs {
		switch s := spec.(type) {
		case *ast.TypeSpec:
			if err := r.emitTypeSpec(pkg, s, fileName, fset); err != nil {
				return err
			}
		case *ast.ValueSpec:
			if err := r.emitValueSpec(pkg, gd, s, fileName, fset); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *run) emitTypeSpec(pkg *packages.Package, ts *ast.TypeSpec, fileName string, fset *token.FileSet) error {
	name := ts.Name.Name
	line := posLine(fset, ts.Pos())
	endLine := posLine(fset, ts.End())

	var kind domainmap.EntityKind
	switch ts.Type.(type) {
	case *ast.StructType:
		kind = domainmap.EntityKindStruct
	case *ast.InterfaceType:
		kind = domainmap.EntityKindInterface
	default:
		kind = domainmap.EntityKindType
	}

	fqn := pkg.PkgPath + "." + name
	ent, err := domainmap.NewCodeEntity(fqn, kind, name, pkg.PkgPath, fileName, line, r.opts.WorkspaceID, "", nil)
	if err != nil {
		return fmt.Errorf("go extractor: type entity %s: %w", fqn, err)
	}
	ent.EndLine = endLine
	r.addEntity(ent)

	// Embeds from struct anonymous fields or interface embedded types.
	switch t := ts.Type.(type) {
	case *ast.StructType:
		if err := r.emitStructEmbeds(pkg, fqn, t); err != nil {
			return err
		}
	case *ast.InterfaceType:
		if err := r.emitIfaceEmbeds(pkg, fqn, t); err != nil {
			return err
		}
	}
	return nil
}

func (r *run) emitStructEmbeds(pkg *packages.Package, fromFQN string, st *ast.StructType) error {
	if st.Fields == nil {
		return nil
	}
	for _, field := range st.Fields.List {
		if len(field.Names) != 0 {
			continue // named field, not an embed
		}
		embedded := extractTypeName(field.Type)
		if embedded == "" {
			continue
		}
		toFQN := pkg.PkgPath + "." + embedded
		if err := r.addRelation(fromFQN, toFQN, domainmap.RelationKindEmbeds, 0.7); err != nil {
			return err
		}
	}
	return nil
}

func (r *run) emitIfaceEmbeds(pkg *packages.Package, fromFQN string, it *ast.InterfaceType) error {
	if it.Methods == nil {
		return nil
	}
	for _, method := range it.Methods.List {
		if len(method.Names) != 0 {
			continue // method declaration, not an embed
		}
		embedded := extractTypeName(method.Type)
		if embedded == "" {
			continue
		}
		toFQN := pkg.PkgPath + "." + embedded
		if err := r.addRelation(fromFQN, toFQN, domainmap.RelationKindEmbeds, 0.7); err != nil {
			return err
		}
	}
	return nil
}

func (r *run) emitValueSpec(pkg *packages.Package, gd *ast.GenDecl, vs *ast.ValueSpec, fileName string, fset *token.FileSet) error {
	var kind domainmap.EntityKind
	switch gd.Tok {
	case token.VAR:
		kind = domainmap.EntityKindVar
	case token.CONST:
		kind = domainmap.EntityKindConst
	default:
		return nil
	}
	for _, nameIdent := range vs.Names {
		if nameIdent == nil {
			continue
		}
		line := posLine(fset, nameIdent.Pos())
		endLine := posLine(fset, vs.End())
		fqn := pkg.PkgPath + "." + nameIdent.Name
		ent, err := domainmap.NewCodeEntity(fqn, kind, nameIdent.Name, pkg.PkgPath, fileName, line, r.opts.WorkspaceID, "", nil)
		if err != nil {
			return fmt.Errorf("go extractor: value entity %s: %w", fqn, err)
		}
		ent.EndLine = endLine
		r.addEntity(ent)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Small helpers
// ---------------------------------------------------------------------------

// recvTypeName extracts the base type name from a receiver type expression,
// unwrapping pointer and generic index nodes.
func recvTypeName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.StarExpr:
		return recvTypeName(e.X)
	case *ast.Ident:
		return e.Name
	case *ast.IndexExpr:
		return recvTypeName(e.X)
	}
	return ""
}

// extractTypeName returns the short name of an embedded field/type expression.
func extractTypeName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.StarExpr:
		return extractTypeName(e.X)
	case *ast.SelectorExpr:
		// Qualified type: pkgAlias.TypeName — return just the type name.
		return e.Sel.Name
	}
	return ""
}

// posLine returns the 1-based line number for a position, or 0 if unknown.
func posLine(fset *token.FileSet, pos token.Pos) int {
	if fset == nil || !pos.IsValid() {
		return 0
	}
	return fset.Position(pos).Line
}

// fileNameFromFset returns the source file name for an AST file, using ToSlash
// for cross-platform consistency.
func fileNameFromFset(fset *token.FileSet, file *ast.File) string {
	if fset == nil {
		return ""
	}
	f := fset.File(file.Pos())
	if f == nil {
		return ""
	}
	return filepath.ToSlash(f.Name())
}
