package structure

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"slices"
	"strings"

	"bluntcode/internal/analyzers"
)

type goPackage struct {
	candidates map[string]location
	references map[string]bool
}

func (p *project) readGo(file string, data []byte) bool {
	set := token.NewFileSet()
	tree, err := parser.ParseFile(set, file, data, parser.SkipObjectResolution|parser.ParseComments)
	if err != nil {
		return false
	}
	key := path.Dir(file) + ":" + tree.Name.Name
	pkg := p.packages[key]
	if pkg == nil {
		pkg = &goPackage{map[string]location{}, map[string]bool{}}
		p.packages[key] = pkg
	}
	// Count test and generated callers, but do not suggest deleting their helpers.
	skip := ast.IsGenerated(tree) || strings.HasSuffix(file, "_test.go")
	declared := map[*ast.Ident]bool{}
	line := func(pos token.Pos) int { return set.PositionFor(pos, false).Line }
	for _, decl := range tree.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		declared[fn.Name] = true
		if skip {
			continue
		}
		at := location{file, line(fn.Pos())}
		if lines := line(fn.End()) - at.line + 1; lines > 100 {
			p.add(at, "long-function", analyzers.SeverityLow, "Long Go function", fmt.Sprintf("%s spans %d lines.", fn.Name.Name, lines), "Consider extracting a coherent operation with its own tests.")
		}
		name := fn.Name.Name
		if fn.Recv == nil && !fn.Name.IsExported() && name != "main" && name != "init" && name != "_" && !hasDirective(fn.Doc) {
			if _, exists := pkg.candidates[name]; exists {
				// Platform-specific implementations can have the same name.
				pkg.references[name] = true
			}
			pkg.candidates[name] = at
		}
	}
	if !skip {
		p.fanout(file, len(tree.Imports))
	}
	ast.Inspect(tree, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.Ident:
			if !declared[n] {
				pkg.references[n.Name] = true
			}
		case *ast.AssignStmt:
			if !skip && n.Tok == token.ASSIGN && len(n.Lhs) == 1 && len(n.Rhs) == 1 {
				left, ok := n.Lhs[0].(*ast.Ident)
				if ok && left.Name != "_" && identifier(n.Rhs[0]) == left.Name {
					p.report(location{file, line(n.Pos())}, "self-assignment", analyzers.SeverityMedium, analyzers.CategoryCorrectness,
						"Variable assigned to itself", "This assignment writes the current value back to the same variable.", "Remove the no-op or check whether the right side should use a different variable.")
				}
			}
		case *ast.BlockStmt:
			if skip {
				return true
			}
			for i, stmt := range n.List {
				if i >= 2 && earlyClose(n.List[i-2], n.List[i-1], stmt) {
					p.report(location{file, line(n.List[i-1].Pos())}, "defer-before-error-check", analyzers.SeverityMedium, analyzers.CategoryCorrectness,
						"Close deferred before checking the error", "Cleanup is registered even when acquisition fails. The returned resource may be nil.", "Handle the error before deferring Close on the returned resource.")
				}
				if _, returned := stmt.(*ast.ReturnStmt); !returned || i+1 == len(n.List) {
					continue
				}
				next := n.List[i+1]
				if _, label := next.(*ast.LabeledStmt); label {
					continue
				}
				p.add(location{file, line(next.Pos())}, "unreachable-statement", analyzers.SeverityMedium, "Unreachable Go statement", "A return exits this block before the next statement can run.", "Remove the statement or move it before the return if it must run.")
				break
			}
		}
		return true
	})
	return true
}

func identifier(expr ast.Expr) string {
	if id, ok := ast.Unparen(expr).(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// Require a direct two-result call, deferred Close on its first result and
// an immediate nil check on its second result. No guesses across branches.
func earlyClose(first, second, third ast.Stmt) bool {
	d, ok := second.(*ast.DeferStmt)
	if !ok || len(d.Call.Args) != 0 {
		return false
	}
	sel, ok := d.Call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Close" {
		return false
	}
	a, ok := first.(*ast.AssignStmt)
	if !ok || len(a.Lhs) != 2 || len(a.Rhs) != 1 {
		return false
	}
	if _, ok := a.Rhs[0].(*ast.CallExpr); !ok {
		return false
	}
	resource, errID := identifier(a.Lhs[0]), identifier(a.Lhs[1])
	if resource == "" || resource == "_" || errID == "" || errID == "_" || identifier(sel.X) != resource {
		return false
	}
	guard, ok := third.(*ast.IfStmt)
	if !ok || guard.Init != nil {
		return false
	}
	cmp, ok := ast.Unparen(guard.Cond).(*ast.BinaryExpr)
	return ok && cmp.Op == token.NEQ && ((identifier(cmp.X) == errID && identifier(cmp.Y) == "nil") || (identifier(cmp.Y) == errID && identifier(cmp.X) == "nil"))
}

func hasDirective(doc *ast.CommentGroup) bool {
	if doc != nil {
		for _, c := range doc.List {
			if strings.HasPrefix(c.Text, "//go:") || strings.HasPrefix(c.Text, "//export ") {
				return true
			}
		}
	}
	return false
}

func (p *project) unusedGo(pkg *goPackage) {
	for _, name := range slices.Sorted(maps.Keys(pkg.candidates)) {
		if !pkg.references[name] {
			p.add(pkg.candidates[name], "unused-function", analyzers.SeverityLow, "Possibly unused Go function", fmt.Sprintf("No other identifier references %s in the selected package files.", name), "Check build variants, generated code and external bindings before removing the function.")
		}
	}
}
