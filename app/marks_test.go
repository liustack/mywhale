package app_test

import (
	"testing"

	"github.com/liustack/mywhale/theme"
)

// 被卡住的那一行，字和别的行一样，右端一个红叹号，和橙点、蓝点站在同一个位置。
func TestAStuckWhaleIsMarkedAtTheEndOfItsRow(t *testing.T) {
	d := open(t, setup{still: true})
	img := d.Image()
	k := float32(img.Bounds().Dx()) / theme.WindowWidth
	red := func(from, to float32) (n int) {
		for y := range img.Bounds().Dy() {
			for x := int(from * k); x < int(to*k); x++ {
				c := img.RGBAAt(x, y)
				if c.R > 240 && c.G < 90 && c.B < 90 {
					n++
				}
			}
		}
		return n
	}
	end := theme.SidebarWidth - theme.SidebarLead
	if n := red(end-theme.IconNote.Size-1, end+1); n < 100 {
		t.Errorf("行的右端只有 %d 个红点，红叹号不在那里", n)
	}
	if n := red(theme.SidebarLead+theme.FaceRow, end-theme.IconNote.Size-1); n > 0 {
		t.Errorf("行里的字还有 %d 个红点", n)
	}
}
