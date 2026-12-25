package app_test

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// 数据在更新时窗口里只有一句话。没更新成就不再说在更新。更新好了就地换成真的窗口，
// 画出来才算打开了。
func TestOpeningWhileTheDataIsUpdated(t *testing.T) {
	o := app.NewOpening(app.Saved{})
	d := ui.NewTesterWith(o.View, theme.WindowWidth, theme.WindowHeight, ui.TesterOptions{Now: noon})
	d.SetLocale("zh-CN")
	d.Advance(time.Second)
	if !d.HasText("正在更新数据…") {
		t.Errorf("更新时窗口里是 %q", said(d))
	}
	o.Undo()
	d.Advance(time.Second)
	if d.HasText("正在更新数据…") || !d.HasText("没更新成，正在恢复原来的数据…") {
		t.Errorf("恢复时窗口里是 %q", said(d))
	}

	shown := 0
	o.Done(app.NewWindow(fake.New(func() time.Time { return noon }, 0).Services(), app.Saved{}), func() { shown++ })
	if shown != 0 {
		t.Error("还没画出来就算打开了")
	}
	d.Advance(time.Second)
	if shown != 1 || d.HasText("没更新成，正在恢复原来的数据…") {
		t.Errorf("换过以后叫了 %d 次，窗口里是 %q", shown, said(d))
	}
	want := ui.NewTesterWith(app.NewWindow(fake.New(func() time.Time { return noon }, 0).Services(), app.Saved{}).View, theme.WindowWidth, theme.WindowHeight, ui.TesterOptions{Now: noon})
	want.SetLocale("zh-CN")
	want.Advance(time.Second)
	if a, b := said(d), said(want); len(b) == 0 || !slices.Equal(a, b) {
		t.Errorf("换过来的窗口里是 %q，直接打开的是 %q", a, b)
	}
	(&desk{Tester: d}).tidy(t)
}

// said 是读屏在窗口里读得到的每一样。
func said(d *ui.Tester) []string {
	var out []string
	for _, at := range d.AccessAll() {
		if at.Name != "" {
			out = append(out, at.Name)
		}
	}
	return out
}
