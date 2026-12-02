package httpx

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The reasons are a public contract: every Problem the base writes uses a Reason* constant from
// Reasons(), and the base never writes an error status around the writer (http.Error).
func TestTheBaseEmitsOnlyListedReasons(t *testing.T) {
	fset := token.NewFileSet()
	consts := reasonConstants(t, fset)
	listed := map[string]bool{}
	for _, s := range Reasons() {
		listed[s.Reason] = true
	}
	for name, value := range consts {
		if !listed[value] {
			t.Errorf("constant %s = %q is not in Reasons()", name, value)
		}
	}
	if len(consts) != len(listed) {
		t.Errorf("%d Reason constants, %d listed reasons", len(consts), len(listed))
	}

	literals := 0
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Test doubles (httpxtest, oidclogintest, ...) are not what a service runs.
		if d.IsDir() && (strings.HasPrefix(d.Name(), ".") && path != ".." || d.Name() == "examples" || strings.HasSuffix(d.Name(), "test")) {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		inHttpx := file.Name.Name == "httpx"
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if sel, ok := n.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Error" && isIdent(sel.X, "http") {
					t.Errorf("%s: http.Error bypasses the ErrorWriter", fset.Position(n.Pos()))
				}
			case *ast.CompositeLit:
				if !isProblemType(n.Type, inHttpx) {
					return true
				}
				literals++
				reason := reasonField(n)
				name := reasonConstName(reason, inHttpx)
				if name == "" || consts[name] == "" {
					t.Errorf("%s: Problem without a Reason* constant", fset.Position(n.Pos()))
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if literals < 15 {
		t.Errorf("found only %d Problem literals: is the walk looking at the base?", literals)
	}
}

func reasonConstants(t *testing.T, fset *token.FileSet) map[string]string {
	file, err := parser.ParseFile(fset, "reasons.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	consts := map[string]string{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			for i, name := range vs.Names {
				if lit, ok := vs.Values[i].(*ast.BasicLit); ok && strings.HasPrefix(name.Name, "Reason") {
					consts[name.Name], _ = strconv.Unquote(lit.Value)
				}
			}
		}
	}
	return consts
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

func isProblemType(e ast.Expr, inHttpx bool) bool {
	if sel, ok := e.(*ast.SelectorExpr); ok {
		return sel.Sel.Name == "Problem" && isIdent(sel.X, "httpx")
	}
	return inHttpx && isIdent(e, "Problem")
}

func reasonField(lit *ast.CompositeLit) ast.Expr {
	for _, elt := range lit.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok && isIdent(kv.Key, "Reason") {
			return kv.Value
		}
	}
	return nil
}

func reasonConstName(e ast.Expr, inHttpx bool) string {
	switch e := e.(type) {
	case *ast.SelectorExpr:
		if isIdent(e.X, "httpx") {
			return e.Sel.Name
		}
	case *ast.Ident:
		if inHttpx {
			return e.Name
		}
	}
	return ""
}
