package kit_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// signs 是 kit 里写着的每一个符号，按 icon.go、symbols.go 里那几段常量分组，另加几个只在 kit 里面用的。
func signs(t *testing.T) (groups []string, names map[string][]string) {
	t.Helper()
	groups, names = []string{"标记"}, map[string][]string{"标记": {"exclamationmark.circle.fill", "checkmark.seal.fill", "hourglass", "hourglass.circle.fill", "questionmark.bubble.fill", "pencil.circle.fill",
		"apple.terminal.circle.fill", "eye.slash.circle.fill", "square.and.pencil.circle.fill", "link.circle.fill", "hand.raised.circle.fill", "book.closed.circle.fill", "trash.circle.fill"}}
	for _, file := range []string{"icon.go", "symbols.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			block, ok := d.(*ast.GenDecl)
			if !ok || block.Tok != token.CONST || !block.Lparen.IsValid() {
				continue
			}
			title := strings.TrimSpace(block.Doc.Text())
			groups = append(groups, title)
			for _, spec := range block.Specs {
				name, err := strconv.Unquote(spec.(*ast.ValueSpec).Values[0].(*ast.BasicLit).Value)
				if err != nil {
					t.Fatal(err)
				}
				names[title] = append(names[title], name)
			}
		}
	}
	return groups, names
}

func TestEveryIconExists(t *testing.T) {
	if !sfsymbols.Available() {
		t.Skip("不是 macOS")
	}
	all := 0
	groups, names := signs(t)
	for _, group := range groups {
		for _, n := range names[group] {
			if n == kit.Whale { // 自己画的
				continue
			}
			all++
			if _, ok := sfsymbols.Image(n, 32, s.RGB(0, 0, 0), sfsymbols.Options{}); !ok {
				t.Errorf("%s里的 %s 系统没有", group, n)
			}
		}
	}
	if all < 80 {
		t.Errorf("只看了 %d 个符号", all)
	}
}

// TestIconSheet 把用到的图标按大小和状态排开，给人看。设了 MYWHALE_SHOTS 才跑。
func TestIconSheet(t *testing.T) {
	dir := os.Getenv("MYWHALE_SHOTS")
	if dir == "" {
		t.Skip("要看图才跑")
	}
	groups, names := signs(t)
	for _, dark := range []bool{false, true} {
		tt := ui.NewTesterWith(func() {
			theme.Apply(ui.Current())
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas), s.Padding(theme.XL), s.Gap(theme.LG)).Children(func() {
				for _, g := range groups {
					ui.Column().Style(s.Gap(theme.SM)).Children(func() {
						ui.Text(g).Style(theme.Headline)
						for _, row := range []struct {
							grade theme.Icon
							ink   s.Color
						}{{theme.IconHero, theme.Secondary}, {theme.IconRow, theme.Label}, {theme.IconRow, theme.Waiting}, {theme.IconNote, theme.Secondary}, {theme.IconNote, theme.Accent}} {
							ui.Row().Style(s.Gap(theme.MD), s.Align(s.Center)).Children(func() {
								for _, n := range names[g] {
									ui.Box().Style(s.Width(theme.Composer), s.Align(s.Center), s.Justify(s.Center)).Children(func() { kit.Icon(n, row.grade, row.ink) })
								}
							})
						}
					})
				}
			})
		}, 1600, 1900, ui.TesterOptions{Dark: dark})
		tt.SetScale(2)
		tt.Frame()
		f, err := os.Create(filepath.Join(dir, map[bool]string{false: "icons-light.png", true: "icons-dark.png"}[dark]))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
		tt.Close()
	}
}

// 画廊里没有画面的文件只剩图标，同一类的文件换个后缀也是同一个图标，声音不和不认识的文件混在一起。
func TestFilesOfOneKindShareAnIcon(t *testing.T) {
	for want, names := range map[string][]string{
		kit.SymText:  {"笔记.md", "笔记.markdown", "信.docx", "信.rtf", "跑.log"},
		kit.SymSheet: {"表.csv", "表.tsv", "账.xlsx", "账.xls"},
		kit.SymFilm:  {"片.mov", "片.mp4", "片.m4v"},
		kit.SymWave:  {"歌.mp3", "歌.m4a", "录音.wav", "录音.aac", "响.aiff", "响.aif", "响.caf"},
		kit.SymCode:  {"a.json", "a.yaml", "a.yml", "a.xml", "a.sql"},
		kit.SymFile:  {"什么.xyz", "没有后缀"},
	} {
		for _, name := range names {
			if got := kit.FileIcon(name); got != want {
				t.Errorf("%s 的图标是 %q，期望 %q", name, got, want)
			}
		}
	}
}
