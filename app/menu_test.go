package app_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// TestMenuShowsWhalesByTheirFaces 守着菜单里的图标：命令用符号，鲸鱼用它自己的头像，
// 没有的那几头不占位置。
func TestMenuShowsWhalesByTheirFaces(t *testing.T) {
	world := fake.New(func() time.Time { return noon }, 0)
	win := app.NewWindow(world.Services(), app.Saved{})
	menu := win.Menu(func(do func()) { do() })
	d := ui.NewTesterWith(win.View, theme.WindowWidth, theme.WindowHeight, ui.TesterOptions{Now: noon})
	defer d.Close()
	d.Advance(time.Second)

	for _, id := range []string{"settings", "new", "rename", "delete", "approve", "deny", "jump", "inbox"} {
		if it := menu.ItemByID(id); it.Icon == nil {
			t.Errorf("「%s」没有图标", it.Label)
		}
	}
	first, second, eighth := menu.ItemByID("whale-1"), menu.ItemByID("whale-2"), menu.ItemByID("whale-8")
	if first.Icon == nil || first.Icon == second.Icon {
		t.Errorf("%s 和 %s 应当各有各的头像", first.Label, second.Label)
	}
	if first.Hidden || !eighth.Hidden {
		t.Errorf("一共七头，第一头 hidden=%v，第八头 hidden=%v", first.Hidden, eighth.Hidden)
	}
}
