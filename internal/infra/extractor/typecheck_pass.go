package extractor

import (
	"fmt"
	"go/ast"
	"go/types"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"golang.org/x/tools/go/packages"
)

// processTypeCheck adds implements and calls relations using full type
// information. It is called only when mode == ExtractModeTypeCheck.
func (r *run) processTypeCheck(pkgs []*packages.Package) error {
	// Collect all named structs and interfaces across all packages.
	type typeEntry struct {
		pkg   *packages.Package
		named *types.Named
	}
	var ifaces []typeEntry
	var structs []typeEntry

	for _, pkg := range pkgs {
		if pkg.Types == nil {
			continue
		}
		scope := pkg.Types.Scope()
		for _, objName := range scope.Names() {
			obj := scope.Lookup(objName)
			tname, ok := obj.(*types.TypeName)
			if !ok {
				continue
			}
			named, ok := tname.Type().(*types.Named)
			if !ok {
				continue
			}
			switch named.Underlying().(type) {
			case *types.Interface:
				ifaces = append(ifaces, typeEntry{pkg, named})
			case *types.Struct:
				structs = append(structs, typeEntry{pkg, named})
			}
		}
	}

	// Emit implements relations: for every struct/interface pair check
	// assignability (struct or *struct satisfies interface).
	for _, s := range structs {
		sFQN := s.pkg.PkgPath + "." + s.named.Obj().Name()
		sPtr := types.NewPointer(s.named)
		for _, iface := range ifaces {
			iFQN := iface.pkg.PkgPath + "." + iface.named.Obj().Name()
			if sFQN == iFQN {
				continue
			}
			ifaceType, ok := iface.named.Underlying().(*types.Interface)
			if !ok {
				continue
			}
			if types.Implements(s.named, ifaceType) || types.Implements(sPtr, ifaceType) {
				// Metadata marks this edge as genuinely type-checker-verified
				// (types.Implements, not syntax) — Confidence alone is NOT a
				// safe proxy for this: tree-sitter's implements detection is
				// purely syntactic and also emits ConfidenceExtracted=1.0 for
				// the SAME RelationKind (CD-DOMAINMAP-SCOPE-OVERLAP-RESIDUALS
				// round-2 review Critical).
				verified := map[string]string{domainmap.MetadataKeyVerifiedBy: domainmap.VerifiedByTypeCheck}
				if err := r.addRelationWithMetadata(sFQN, iFQN, domainmap.RelationKindImplements, domainmap.ConfidenceExtracted, verified); err != nil {
					return fmt.Errorf("go extractor: implements: %w", err)
				}
				// Emit method-level implements edges so interface-dispatched methods are not flagged as orphans.
				for i := 0; i < ifaceType.NumMethods(); i++ {
					m := ifaceType.Method(i)
					if err := r.addRelationWithMetadata(sFQN+"."+m.Name(), iFQN+"."+m.Name(), domainmap.RelationKindImplements, domainmap.ConfidenceExtracted, verified); err != nil {
						return fmt.Errorf("go extractor: method implements: %w", err)
					}
				}
			}
		}
	}

	// Emit calls relations from types.Info.Uses per package.
	for _, pkg := range pkgs {
		if err := r.emitCalls(pkg); err != nil {
			return err
		}
	}
	return nil
}

// emitCalls walks top-level function declarations in pkg and emits a calls
// relation for every function or method call found in the body, using the
// type-checked Uses map for precise callee resolution.
func (r *run) emitCalls(pkg *packages.Package) error {
	if pkg.TypesInfo == nil {
		return nil
	}
	info := pkg.TypesInfo

	for _, file := range pkg.Syntax {
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil || fd.Name == nil {
				continue
			}

			callerFQN := funcDeclFQN(pkg.PkgPath, fd)
			if callerFQN == "" {
				continue
			}

			// Walk the function body for call expressions.
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				ce, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				calleeFQN := resolveCalleeFQN(ce.Fun, info)
				if calleeFQN == "" || calleeFQN == callerFQN {
					return true
				}
				// Ignore errors; an invalid relation kind is impossible here,
				// and duplicate suppression is handled inside addRelation.
				_ = r.addRelation(callerFQN, calleeFQN, domainmap.RelationKindCalls, 1.0)
				return true
			})
		}
	}
	return nil
}

// funcDeclFQN constructs the fully-qualified name for a function or method
// declaration. Returns "" if the receiver type name cannot be determined.
func funcDeclFQN(pkgPath string, fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return pkgPath + "." + fd.Name.Name
	}
	recv := recvTypeName(fd.Recv.List[0].Type)
	if recv == "" {
		return ""
	}
	return pkgPath + "." + recv + "." + fd.Name.Name
}

// resolveCalleeFQN resolves the FQN of the callee from a call expression's
// function sub-expression, using the type-checker's Uses map.
// Returns "" when the callee cannot be resolved (builtins, type conversions,
// function literals, etc.).
func resolveCalleeFQN(expr ast.Expr, info *types.Info) string {
	var ident *ast.Ident
	switch e := expr.(type) {
	case *ast.Ident:
		ident = e
	case *ast.SelectorExpr:
		ident = e.Sel
	default:
		return ""
	}

	obj, ok := info.Uses[ident]
	if !ok || obj == nil {
		return ""
	}
	fn, ok := obj.(*types.Func)
	if !ok {
		return "" // builtin or type conversion
	}

	sig, ok := fn.Type().(*types.Signature)
	if !ok {
		return ""
	}

	if sig.Recv() != nil {
		// Method: <recvPkgPath>.<RecvTypeName>.<MethodName>
		recvT := sig.Recv().Type()
		if ptr, ok := recvT.(*types.Pointer); ok {
			recvT = ptr.Elem()
		}
		named, ok := recvT.(*types.Named)
		if !ok {
			return ""
		}
		recvPkg := named.Obj().Pkg()
		if recvPkg == nil {
			return ""
		}
		return recvPkg.Path() + "." + named.Obj().Name() + "." + fn.Name()
	}

	// Top-level function: <pkgPath>.<FuncName>
	if fn.Pkg() == nil {
		return ""
	}
	return fn.Pkg().Path() + "." + fn.Name()
}
