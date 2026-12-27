package app_test

import (
	"image"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// 右栏每一行的字只从两条竖线起：行首没有图标的从 MD 起，有图标的从 Lead 起，图标自己待在 LeadBox 里。
// 各组各差几点，竖着看过去就是一条毛边。
func TestTheRightColumnHasTwoLanes(t *testing.T) {
	seen := map[string]int{}
	for name, d := range map[string]*desk{
		"小鲸":     open(t, setup{h: 1600, w: theme.WindowWidth}),
		"发版":     open(t, setup{h: 1600, w: theme.WindowWidth, saved: app.Saved{Whale: fake.Release}}),
		"刚接手的鲸鱼": func() *desk { d, _ := taken(t, setup{h: 1600, w: theme.WindowWidth}); return d }(),
		"全部产物":   func() *desk { d := open(t, setup{h: 1600, w: theme.WindowWidth}); d.tap(t, "全部 7 个"); return d }(),
	} {
		img := d.Image()
		for _, a := range d.AccessAll() {
			right := a.Bounds.X == theme.WindowWidth-theme.InspectorWidth+theme.PanelInset && a.Bounds.W == theme.InspectorWidth-2*theme.PanelInset
			if a.Role != ui.RoleButton || !right || a.Bounds.H < theme.Row {
				continue
			}
			lane := laneOf(img, a.Bounds)
			seen[lane]++
			if lane == "" {
				t.Errorf("%s：「%s」的字不在两条线上", name, a.Name)
			}
		}
	}
	if seen["MD"] == 0 || seen["Lead"] == 0 {
		t.Errorf("两条线都该量到：%v", seen)
	}
}

// laneOf 说一行的字从哪条线起，都不是就是空的。
func laneOf(img *image.RGBA, row ui.Rect) string {
	const scale = 2
	light := func(x, y int) int {
		c := img.RGBAAt(x, y)
		return int(c.R) + int(c.G) + int(c.B)
	}
	x0, y0, y1 := int(row.X*scale), int((row.Y+2)*scale), int((row.Y+row.H-2)*scale)
	paper := light(x0+scale, y0)
	inked := func(from, to float32) []bool { // 从 from 到 to 每一列有没有墨
		var out []bool
		for x := x0 + int(from*scale); x < x0+int(to*scale); x++ {
			out = append(out, slices.ContainsFunc(span(y0, y1), func(y int) bool { return paper-light(x, y) > 60 }))
		}
		return out
	}
	some := func(cols []bool) bool { return slices.Contains(cols, true) }
	if some(inked(0, theme.MD-1)) {
		return ""
	}
	// 有图标的：图标和字之间那一条是空的，字紧跟着 Lead 起。
	if !some(inked(theme.Lead-theme.SM+1, theme.Lead-0.5)) && some(inked(theme.Lead-0.5, theme.Lead+3)) && some(inked(theme.MD, theme.Lead-theme.SM)) {
		return "Lead"
	}
	// 没有图标的：从 MD 起就是字，中间没有图标和字之间那样的大空档。
	blank := 0
	for i, on := range inked(theme.MD, theme.Lead) {
		if on {
			blank = 0
			continue
		}
		if blank++; blank > 5*scale || i == 3*scale && blank > 3*scale {
			return ""
		}
	}
	return "MD"
}

func span(from, to int) []int {
	out := make([]int, 0, to-from)
	for i := from; i < to; i++ {
		out = append(out, i)
	}
	return out
}
