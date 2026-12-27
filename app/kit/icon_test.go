package kit_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// ours 是自己画的，system 是用到的系统符号，按用处分组。
var (
	ours   = []string{kit.Whale}
	system = map[string][]string{
		"按钮": {"plus", "sidebar.left", "magnifyingglass", "square.and.pencil", "arrow.up", "arrow.down", "stop.fill", "chevron.up", "chevron.down", "chevron.right", "chevron.up.chevron.down", "xmark", "arrow.down.circle.fill"},
		"概念": {kit.Inbox, kit.Task, kit.Memory, kit.HandOut, kit.HandIn, kit.Routine, kit.Reminder, kit.Artifact, kit.Skill, kit.Plug, kit.Goal, "gearshape", "folder", "terminal", "link", "pencil.line", "questionmark.bubble", "eye.slash", "paperclip", "curlybraces", "ellipsis", "arrow.triangle.pull", "arrow.triangle.branch", "checkmark.rectangle.stack"},
		"菜单": {"pencil", "pin", "pin.slash", "trash", "stop", "arrow.uturn.backward", "arrow.down.to.line", "arrow.down.circle", "info.circle", "textformat.size", "textformat.size.larger", "textformat.size.smaller", "eye", "arrow.up.forward.app", "text.bubble", "play", "document.on.document", "arrow.clockwise", "minus.circle"},
		"文件": {"doc", "doc.text", "doc.richtext", "tablecells", "photo", "chevron.left.forwardslash.chevron.right", "archivebox"},
		"结果": {"checkmark", "exclamationmark.circle", "checkmark.seal.fill", "checkmark.circle.dotted", "xmark.circle.fill", "stop.circle.fill", "exclamationmark.circle.fill", "clock.badge.xmark.fill", "arrow.forward.circle.fill", "info.circle.fill", "wifi.slash", "pin.fill", "clock"},
		"标记": {"exclamationmark.circle.fill", "checkmark.seal.fill", "hourglass", "hourglass.circle.fill", "questionmark.bubble.fill", "pencil.circle.fill", "apple.terminal.circle.fill", "eye.slash.circle.fill", "plus.circle.fill", "link.circle.fill", "book.closed.circle.fill"},
		"方块": {"gear", "bell.badge.fill", "chart.bar.fill", "book.closed.fill", "powerplug.fill", "globe", "cursorarrow", "folder.fill"},
		"整页": {"square.and.arrow.down", "trash"},
	}
)

func TestEveryIconExists(t *testing.T) {
	if !sfsymbols.Available() {
		t.Skip("不是 macOS")
	}
	for group, names := range system {
		for _, n := range names {
			if _, ok := sfsymbols.Image(n, 32, s.RGB(0, 0, 0), sfsymbols.Options{}); !ok {
				t.Errorf("%s里的 %s 系统没有", group, n)
			}
		}
	}
}

// TestIconSheet 把用到的图标按大小和状态排开，给人看。设了 MYWHALE_SHOTS 才跑。
func TestIconSheet(t *testing.T) {
	dir := os.Getenv("MYWHALE_SHOTS")
	if dir == "" {
		t.Skip("要看图才跑")
	}
	groups := []struct {
		title string
		names []string
	}{{"自己画的", ours}, {"概念", system["概念"]}, {"按钮", system["按钮"]}, {"菜单", system["菜单"]}, {"文件", system["文件"]}, {"结果", system["结果"]}, {"整页", system["整页"]}, {"标记", system["标记"]}, {"方块", system["方块"]}}
	for _, dark := range []bool{false, true} {
		tt := ui.NewTesterWith(func() {
			theme.Apply(ui.Current())
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas), s.Padding(theme.XL), s.Gap(theme.LG)).Children(func() {
				for _, g := range groups {
					ui.Column().Style(s.Gap(theme.SM)).Children(func() {
						ui.Text(g.title).Style(theme.Headline)
						for _, row := range []struct {
							grade theme.Icon
							ink   s.Color
						}{{theme.IconHero, theme.Secondary}, {theme.IconRow, theme.Label}, {theme.IconRow, theme.Waiting}, {theme.IconNote, theme.Secondary}, {theme.IconNote, theme.Accent}} {
							ui.Row().Style(s.Gap(theme.MD), s.Align(s.Center)).Children(func() {
								for _, n := range g.names {
									ui.Box().Style(s.Width(theme.Composer), s.Align(s.Center), s.Justify(s.Center)).Children(func() { kit.Icon(n, row.grade, row.ink) })
								}
							})
						}
					})
				}
			})
		}, 1000, 1600, ui.TesterOptions{Dark: dark})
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
