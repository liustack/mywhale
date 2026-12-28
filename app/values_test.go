package app_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// 界面代码里数得过来、不归 theme 管的数。加一个之前先想想是不是该进 theme。
var counted = map[string]string{
	"MaxLines": "数的是最多几行字，不是尺寸",
	"ZIndex":   "数的是谁盖着谁的次序",
}

// guarded 是带含义的颜色，只有 kit 里的标记能用。页面要标一处，去 kit 要 Ask、Dot、Seal、Warn、Delete，
// 不然画出来的那一处测试数不到。
var guarded = []string{"Waiting", "Bad", "Good", "Unseen", "GoodInk", "BadInk", "OnMark"}

var hex = regexp.MustCompile(`^["\x60]#([0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})["\x60]$`)

// strays 找一个文件里自己写的颜色和尺寸。
func strays(set *token.FileSet, file *ast.File) (out []string) {
	say := func(n ast.Node, format string, a ...any) {
		out = append(out, fmt.Sprintf("%s：%s", set.Position(n.Pos()), fmt.Sprintf(format, a...)))
	}
	names := map[string]string{} // 这个文件里叫什么，是哪个包
	for _, im := range file.Imports {
		p := strings.Trim(im.Path.Value, `"`)
		name := p[strings.LastIndex(p, "/")+1:]
		if im.Name != nil {
			name = im.Name.Name
		}
		names[name] = p
	}
	from := func(e ast.Expr) (pkg, name string) {
		if sel, ok := e.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok {
				return names[id.Name], sel.Sel.Name
			}
		}
		return "", ""
	}
	const style, tokens = "github.com/egoist/mygo/style", "github.com/liustack/mywhale/theme"
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if pkg, name := from(n); pkg == tokens && slices.Contains(guarded, name) {
				say(n, "用了 theme.%s，带含义的颜色去 kit 里要", name)
			}
		case *ast.CompositeLit:
			if pkg, name := from(n.Type); pkg == "image/color" {
				say(n, "自己写了一个 color.%s，颜色放进 theme", name)
			} else if pkg == tokens {
				say(n, "自己写了一个 theme.%s，放进 theme", name)
			}
		case *ast.BasicLit:
			if n.Kind == token.STRING && hex.MatchString(n.Value) {
				say(n, "自己写了颜色 %s，放进 theme", n.Value)
			}
		case *ast.CallExpr:
			pkg, name := from(n.Fun)
			if pkg != style || counted[name] != "" {
				return true
			}
			if name == "Hex" || name == "RGB" || name == "RGBA" {
				if slices.ContainsFunc(n.Args, func(e ast.Expr) bool { _, ok := e.(*ast.BasicLit); return ok }) { // 把别处算好的颜色换个样子不算，头像就是
					say(n, "用 s.%s 自己调了颜色，放进 theme", name)
				}
				return true
			}
			for _, arg := range n.Args {
				for _, lit := range sizes(arg) {
					say(lit, "s.%s 里写死了 %s，放进 theme", name, lit.Value)
				}
			}
		}
		return true
	})
	return out
}

// sizes 是一个参数里写死的数。0 和 1 是没有和满，不算。乘以 2、除以 2 是两边和一半，也不算。
// 参数里的函数和别的调用自己会再查一遍，不往里看。
func sizes(e ast.Expr) (out []*ast.BasicLit) {
	number := func(e ast.Expr) *ast.BasicLit {
		if lit, ok := e.(*ast.BasicLit); ok && (lit.Kind == token.INT || lit.Kind == token.FLOAT) && lit.Value != "0" && lit.Value != "1" {
			return lit
		}
		return nil
	}
	switch e := e.(type) {
	case *ast.BasicLit:
		if lit := number(e); lit != nil {
			out = append(out, lit)
		}
	case *ast.UnaryExpr:
		return sizes(e.X)
	case *ast.ParenExpr:
		return sizes(e.X)
	case *ast.BinaryExpr:
		half := e.Op == token.MUL || e.Op == token.QUO
		for _, x := range []ast.Expr{e.X, e.Y} {
			if lit := number(x); half && lit != nil && lit.Value == "2" {
				continue
			}
			out = append(out, sizes(x)...)
		}
	}
	return out
}

// 颜色、字号、圆角、间距只从 theme 来，带含义的颜色只从 kit 来。
func TestViewsTakeTheirValuesFromTheTheme(t *testing.T) {
	set, seen := token.NewFileSet(), 0
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && (path == "kit" || path == "fake" || path == "testdata"): // kit 是造控件的地方，fake 是假数据
			return filepath.SkipDir
		case d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go"):
			return nil
		}
		file, err := parser.ParseFile(set, path, nil, 0)
		if err != nil {
			return err
		}
		seen++
		for _, s := range strays(set, file) {
			t.Error(s)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen < 40 {
		t.Errorf("只看了 %d 个文件，多半是走错了地方", seen)
	}
}

// lined 是能在行和行之间画线的地方：设置窗口的三页，和系统设置一样。别处靠行高和留白分开。
var lined = []string{"settings.go", "notices/", "folders/", "spending/", "models/settings.go"}

func TestOnlySettingsDrawLinesBetweenRows(t *testing.T) {
	rule := regexp.MustCompile(`\bkit\.(Rule|Rows)\(`)
	drawn := 0
	err := filepath.WalkDir(".", func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil || !rule.Match(src) {
			return err
		}
		drawn++
		if !slices.ContainsFunc(lined, func(at string) bool { return strings.HasPrefix(filepath.ToSlash(path), at) }) {
			t.Errorf("%s 在内容里画了线", path)
		}
		return nil
	})
	if err != nil || drawn == 0 {
		t.Fatalf("看了 %d 个画线的文件：%v", drawn, err)
	}
}

// 守门的自己也要试：该拦的拦得住，不该拦的放过去。
func TestStrayValuesAreCaught(t *testing.T) {
	const head = "package x\nimport (\n\"image/color\"\ns \"github.com/egoist/mygo/style\"\n\"github.com/liustack/mywhale/theme\"\n)\nvar _ = "
	for line, bad := range map[string]bool{
		`color.RGBA{255, 0, 0, 255}`:                   true,
		`s.Hex("#ff0000")`:                             true,
		`s.RGB(1, 2, 3)`:                               true,
		`theme.Icon{Size: 14}`:                         true,
		`"#FF383C"`:                                    true,
		`s.TextColor(theme.Bad)`:                       true,
		`s.Padding(0, 12)`:                             true,
		`s.Width(-6.5)`:                                true,
		`s.Width(theme.MD + 3)`:                        true,
		`s.MaxWidth(s.Percent(50))`:                    true,
		`func() any { return s.Gap(10) }`:              true,
		`s.Padding(0, theme.MD)`:                       false,
		`s.Width(theme.ToggleWidth + 2*theme.MD)`:      false,
		`s.RGB(c.R, c.G, c.B)`:                         false,
		`s.Grow(1)`:                                    false,
		`s.MaxLines(3)`:                                false,
		`s.TextColor(theme.Secondary)`:                 false,
		`"#1 的事"`:                                      false,
		`s.Of(s.Height(theme.Dot/2), s.MaxLines(200))`: false,
	} {
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, "x.go", head+line, 0)
		if err != nil {
			t.Fatal(line, err)
		}
		if got := strays(set, file); (len(got) > 0) != bad {
			t.Errorf("%s 拦下来的是 %q", line, got)
		}
	}
}

// 转圈全应用一种，是 kit.Busy。mygo 自带的那种深浅和大小都不一样，页面里不用。
func TestOneSpinnerEverywhere(t *testing.T) {
	seen := 0
	err := filepath.WalkDir(".", func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if strings.Contains(string(src), "kit.Busy(") {
			seen++
		}
		if strings.Contains(string(src), "ui.Spinner(") {
			t.Errorf("%s 用了 ui.Spinner，换成 kit.Busy", path)
		}
		return err
	})
	if err != nil || seen == 0 {
		t.Fatalf("看到 %d 个转圈的文件：%v", seen, err)
	}
}
