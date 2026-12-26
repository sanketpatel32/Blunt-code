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
		case *ast.BlockStmt:
			if skip {
				return true
			}
			for i, stmt := range n.List {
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
