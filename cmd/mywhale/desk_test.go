package main

import (
	"testing"

	"github.com/egoist/mygo"
)

// 设置窗口换了页：左上角不动，只变高矮。屏幕底下放不下就往上挪，右边放不下就往左挪，再大也不出屏幕。
func TestTheSettingsWindowStaysOnTheScreen(t *testing.T) {
	area := mygo.Rectangle{X: 0, Y: 30, Width: 1440, Height: 800}
	for _, c := range []struct {
		name          string
		was           mygo.Rectangle
		width, height float32
		want          mygo.Rectangle
	}{
		{"变高", mygo.Rectangle{X: 400, Y: 100, Width: 480, Height: 300}, 480, 519.2, mygo.Rectangle{X: 400, Y: 100, Width: 480, Height: 520}},
		{"变矮", mygo.Rectangle{X: 400, Y: 100, Width: 480, Height: 520}, 480, 300, mygo.Rectangle{X: 400, Y: 100, Width: 480, Height: 300}},
		{"底下放不下", mygo.Rectangle{X: 400, Y: 600, Width: 480, Height: 200}, 480, 500, mygo.Rectangle{X: 400, Y: 330, Width: 480, Height: 500}},
		{"右边放不下", mygo.Rectangle{X: 950, Y: 100, Width: 480, Height: 300}, 739, 300, mygo.Rectangle{X: 701, Y: 100, Width: 739, Height: 300}},
		{"比屏幕还高", mygo.Rectangle{X: 400, Y: 100, Width: 480, Height: 300}, 480, 1200, mygo.Rectangle{X: 400, Y: 30, Width: 480, Height: 800}},
		{"原来就有一截在左边外面", mygo.Rectangle{X: -40, Y: 100, Width: 480, Height: 300}, 480, 320, mygo.Rectangle{X: 0, Y: 100, Width: 480, Height: 320}},
	} {
		if got := placed(c.was, c.width, c.height, area); got != c.want {
			t.Errorf("%s：摆在 %+v，应当是 %+v", c.name, got, c.want)
		}
	}
}

// 为开一栏撑宽主窗口：左边不动，右边放不下就往左挪，撑到可用区域那么宽为止。高矮不变，从不变窄。
func TestTheMainWindowGrowsWithinTheWorkArea(t *testing.T) {
	area := mygo.Rectangle{X: 0, Y: 30, Width: 1440, Height: 800}
	for _, c := range []struct {
		name string
		was  mygo.Rectangle
		need float32
		want mygo.Rectangle
	}{
		{"右边放得下", mygo.Rectangle{X: 100, Y: 60, Width: 900, Height: 700}, 1039.5, mygo.Rectangle{X: 100, Y: 60, Width: 1040, Height: 700}},
		{"右边放不下", mygo.Rectangle{X: 500, Y: 60, Width: 900, Height: 700}, 1040, mygo.Rectangle{X: 400, Y: 60, Width: 1040, Height: 700}},
		{"比屏幕还宽", mygo.Rectangle{X: 100, Y: 60, Width: 900, Height: 700}, 1800, mygo.Rectangle{X: 0, Y: 60, Width: 1440, Height: 700}},
		{"已经够宽", mygo.Rectangle{X: 100, Y: 60, Width: 1200, Height: 700}, 1040, mygo.Rectangle{X: 100, Y: 60, Width: 1200, Height: 700}},
		{"跨着两块屏幕", mygo.Rectangle{X: 100, Y: 60, Width: 1600, Height: 700}, 1800, mygo.Rectangle{X: 100, Y: 60, Width: 1600, Height: 700}},
		{"左边有一截在外面", mygo.Rectangle{X: -40, Y: 60, Width: 900, Height: 700}, 1040, mygo.Rectangle{X: 0, Y: 60, Width: 1040, Height: 700}},
		{"第二块屏幕在左边", mygo.Rectangle{X: -900, Y: 60, Width: 900, Height: 700}, 1040, mygo.Rectangle{X: -1040, Y: 60, Width: 1040, Height: 700}},
	} {
		a := area
		if c.name == "第二块屏幕在左边" {
			a.X = -1440
		}
		if got := grown(c.was, c.need, a); got != c.want {
			t.Errorf("%s：摆在 %+v，应当是 %+v", c.name, got, c.want)
		}
	}
}
