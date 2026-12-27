package enginetest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// Codes gives every constant the engine declares of a type, such as
// NoticeKind, for a test that each has its words. One that is added later is
// in it without anybody thinking of that.
func Codes(t *testing.T, name string) []string { return CodesOf(t, "engine", name) }

// CodesOf gives those of a business package.
func CodesOf(t *testing.T, pkg, name string) []string {
	t.Helper()
	_, here, _, _ := runtime.Caller(0)
	pkgs, err := parser.ParseDir(token.NewFileSet(), filepath.Join(filepath.Dir(here), "..", "..", pkg), func(f fs.FileInfo) bool {
		return !strings.HasSuffix(f.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	ast.Inspect(pkgs[pkg], func(n ast.Node) bool {
		v, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		if of, ok := v.Type.(*ast.Ident); !ok || of.Name != name {
			return true
		}
		for _, x := range v.Values {
			l, ok := x.(*ast.BasicLit)
			if !ok {
				continue
			}
			s, err := strconv.Unquote(l.Value)
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, s)
		}
		return true
	})
	if len(all) == 0 {
		t.Fatalf("%s has no constants of the type %s", pkg, name)
	}
	return all
}
