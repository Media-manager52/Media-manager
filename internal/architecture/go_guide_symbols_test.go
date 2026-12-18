package architecture

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// guideSymbols reads declarations without importing application packages or
// including source text, literal values or credentials in the export.
func guideSymbols(t *testing.T, file string) []string {
	t.Helper()
	set := token.NewFileSet()
	f, err := parser.ParseFile(set, file, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	symbols := []string{}
	add := func(id *ast.Ident) {
		if id.Name != "_" {
			symbols = append(symbols, fmt.Sprintf("%s:%d", id.Name, set.Position(id.Pos()).Line))
		}
	}
	for _, decl := range f.Decls {
		switch node := decl.(type) {
		case *ast.FuncDecl:
			add(node.Name)
		case *ast.GenDecl:
			for _, spec := range node.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					add(s.Name)
				case *ast.ValueSpec:
					for _, id := range s.Names {
						add(id)
					}
				}
			}
		}
	}
	return symbols
}

func hasGuideSymbol(symbols []string, cell string) bool {
	if len(symbols) == 0 {
		return cell == "—"
	}
	for _, symbol := range symbols {
		name, _, _ := strings.Cut(symbol, ":")
		if cell == "`"+name+"`" {
			return true
		}
	}
	return false
}
