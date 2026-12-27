package app_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
)

// 页面里不直接写符号名，只用 kit 里的常量，一个意思才只有一个图标。
// 带点的名字（folder.fill）在哪都算，不带点的（folder）常常只是个普通的词，写在要图标的地方才算。
func TestPagesNameNoSymbols(t *testing.T) {
	if !sfsymbols.Available() {
		t.Skip("不是 macOS")
	}
	symbol := regexp.MustCompile(`^[a-z0-9]+(\.[a-z0-9]+)*$`)
	takes := []string{"Icon", "MenuIcon", "ToolButton", "QuietIcon", "IconMenu", "Fact", "Blank", "Ask", "Head", "RoundButton"}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if slices.Contains([]string{"kit", "fake", "testdata", "gallery/spike", "gallery/appcheck", "gallery/stagecheck"}, path) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		set := token.NewFileSet()
		f, err := parser.ParseFile(set, path, src, 0)
		if err != nil {
			return err
		}
		asked := map[ast.Expr]bool{} // 写在要图标的地方的
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if sel, ok := n.Fun.(*ast.SelectorExpr); ok && len(n.Args) > 0 && slices.Contains(takes, sel.Sel.Name) {
					asked[n.Args[0]] = true
				}
			case *ast.KeyValueExpr:
				if k, ok := n.Key.(*ast.Ident); ok && strings.EqualFold(k.Name, "icon") {
					asked[n.Value] = true
				}
			case *ast.BasicLit:
				name, _ := strconv.Unquote(n.Value)
				if n.Kind != token.STRING || !symbol.MatchString(name) || !asked[n] && !strings.Contains(name, ".") {
					return true
				}
				if _, ok := sfsymbols.Image(name, 16, s.RGB(0, 0, 0), sfsymbols.Options{}); ok {
					t.Errorf("%s 直接写了符号名 %q，用 kit 里的常量", set.Position(n.Pos()), name)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
