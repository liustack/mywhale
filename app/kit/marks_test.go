package kit_test

import (
	"image"
	"slices"
	"testing"

	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/kit/kittest"
	"github.com/liustack/mywhale/theme"
)

// shown 把一个标记画在纸面上，返回那张图。
func shown(t *testing.T, dark bool, draw func()) image.Image {
	t.Helper()
	tt := ui.NewTesterWith(func() {
		theme.Apply(ui.Current())
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas), s.Align(s.Center), s.Justify(s.Center)).Children(draw)
	}, 60, 60, ui.TesterOptions{Dark: dark})
	tt.SetScale(2)
	tt.Frame()
	defer tt.Close()
	return tt.Image()
}

// count 数一张图里离 want 不远的点。
func count(img image.Image, want [3]uint8) (n int) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			near := true
			for i, v := range [3]uint32{r, g, bl} {
				if d := int(v>>8) - int(want[i]); d < -8 || d > 8 {
					near = false
				}
			}
			if near {
				n++
			}
		}
	}
	return n
}

var white = [3]uint8{255, 255, 255}

// 带含义的标记，里面的记号在深色里也是白的，不是透出底色的一个洞。
func TestTheSignInAMarkIsWhite(t *testing.T) {
	if !sfsymbols.Available() {
		t.Skip("不是 macOS")
	}
	for name, ink := range map[string]s.Color{"exclamationmark.circle.fill": theme.Bad, "checkmark.seal.fill": theme.Good} {
		if n := count(shown(t, true, func() { kit.Icon(name, theme.IconHero, ink) }), white); n < 40 {
			t.Errorf("%s 里只有 %d 个白点", name, n)
		}
	}
}

// 整个是一层的实心符号照样涂成那个颜色，不会变成白的一块。
func TestAPlainSolidIconKeepsItsColor(t *testing.T) {
	if !sfsymbols.Available() {
		t.Skip("不是 macOS")
	}
	if n := count(shown(t, true, func() { kit.Icon("folder.fill", theme.IconHero, theme.Bad) }), white); n > 0 {
		t.Errorf("红的文件夹里有 %d 个白点", n)
	}
}

// 在等你的卡片上，线条图标换成带底的，橙底白记号。
func TestLeadOfWhatWaitsIsSolid(t *testing.T) {
	if !sfsymbols.Available() {
		t.Skip("不是 macOS")
	}
	orange := [3]uint8{255, 146, 48}
	for _, name := range []string{kit.SymQuestion, kit.SymChange, kit.SymCommand, kit.SymHidden, kit.SymCompose, kit.Web, kit.Yours, kit.Skill, kit.Stuck, kit.Routine, kit.SymDelete} {
		img := shown(t, true, func() { kit.Ask(name, "一件事", "", nil) })
		if o, w := count(img, orange), count(img, white); o < 100 || w < 5 {
			t.Errorf("%s 画出来 %d 个橙点 %d 个白点", name, o, w)
		}
	}
}

// 每一处带颜色的标记画出来正好报一次，说清是哪种、哪件事。守着「一件事只报一次」的测试照它数，
// 这里漏一声，那边就白守了。没颜色的一声不响。
func TestEveryMarkReportsItselfOnce(t *testing.T) {
	no, yes := func() bool { return false }, func() bool { return true }
	for name, c := range map[string]struct {
		draw func()
		want []kit.Tone
	}{
		"在等你的标题": {func() { kit.Ask("terminal", "甲", "", nil) }, []kit.Tone{kit.Asks}},
		"平常的标题":  {func() { kit.Head("terminal", "", nil) }, nil},
		"红叹号":    {func() { kit.Warn("甲") }, []kit.Tone{kit.Alarm}},
		"收不回的按钮": {func() { kit.Delete("删", "甲", func() {}) }, []kit.Tone{kit.Gone}},
		"平常的按钮":  {func() { kit.Button("删", kit.Plain, func() {}) }, nil},
		"没点开的章":  {func() { kit.Seal("甲", no) }, nil},
		"点开了的章":  {func() { kit.Seal("甲", yes) }, []kit.Tone{kit.Checked}},
		"橙点":     {func() { kit.Dot("甲", func() kit.Tone { return kit.Asks }, no) }, []kit.Tone{kit.Asks}},
		"蓝点":     {func() { kit.Dot("甲", func() kit.Tone { return kit.News }, no) }, []kit.Tone{kit.News}},
		"选中行上的点": {func() { kit.Dot("甲", func() kit.Tone { return kit.Asks }, yes) }, []kit.Tone{kit.Asks}},
		"头像上的圆": {func() {
			ui.Box().Style(s.Size(theme.LG)).Draw(func(p *ui.Painter, r ui.Rect) { kit.PaintAsk(p, r, "甲") })
		}, []kit.Tone{kit.Asks}},
		"数":       {func() { kit.Tally("6", no) }, nil},
		"照实写的一句话": {func() { kit.Plainly("没做成") }, nil},
	} {
		tt := ui.NewTesterWith(func() {
			theme.Apply(ui.Current())
			ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas)).Children(c.draw)
		}, 90, 60, ui.TesterOptions{})
		tt.Frame()
		var got []kit.Tone
		for _, f := range kittest.Flags(tt) {
			if f.Of != "甲" {
				t.Errorf("%s：说的是 %q", name, f.Of)
			}
			got = append(got, f.Tone)
		}
		tt.Close()
		if !slices.Equal(got, c.want) {
			t.Errorf("%s：报了 %v，应当是 %v", name, got, c.want)
		}
	}
}
