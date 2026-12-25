package kit_test

import (
	"image"
	"testing"

	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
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
	for name, ink := range map[string]s.Color{kit.Fault: theme.Bad, kit.Proved: theme.Good} {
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
	for _, name := range []string{"questionmark.bubble", "pencil.line", "terminal", "eye.slash", kit.Skill, kit.Task} {
		img := shown(t, true, func() { kit.Lead(name, theme.Waiting) })
		if o, w := count(img, orange), count(img, white); o < 100 || w < 5 {
			t.Errorf("%s 画出来 %d 个橙点 %d 个白点", name, o, w)
		}
	}
}

// 徽标在选中的行上只剩数，不在的时候是橙底。
func TestBadgeLosesItsGroundOnTheChosenRow(t *testing.T) {
	orange := [3]uint8{255, 141, 40}
	badge := func(on bool) int {
		return count(shown(t, false, func() { kit.Badge("6", func() bool { return on }) }), orange)
	}
	if off, on := badge(false), badge(true); off < 400 || on != 0 {
		t.Errorf("平常 %d 个橙点，选中了 %d 个", off, on)
	}
}
