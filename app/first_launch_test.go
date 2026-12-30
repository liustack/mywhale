package app_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// installed 是装好以后头一次打开时读到的样子。
func installed(t *testing.T) app.Saved {
	t.Helper()
	saved, err := app.Load(filepath.Join(t.TempDir(), "window.json"))
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func onlyOne() *fake.World { return fake.Empty(func() time.Time { return noon }) }

// second 是小鲸提议另开一个目标，你同意了。
func (d *desk) second(t *testing.T) {
	t.Helper()
	d.win.Go(fake.Main) // 提议在小鲸的对话里
	d.world.Propose()
	d.Advance(time.Second)
	d.tap(t, "创建")
	d.Advance(settle)
	d.Advance(settle)
}

// 第一次打开左栏收着，有了第二个目标自己打开。
func TestTheSidebarWaitsForASecondGoal(t *testing.T) {
	d := open(t, setup{world: onlyOne(), saved: installed(t)})
	d.columns(t, "第一次打开", false, true)
	d.second(t)
	d.columns(t, "同意开新目标以后", true, true)
	if d.win.Now().HideSidebar {
		t.Error("打开了的左栏记成了收着")
	}
	d.tidy(t)
}

// 还只有一个目标时关了再打开，接着收着，接着等。
func TestTheSidebarStillWaitsAfterReopening(t *testing.T) {
	d := open(t, setup{world: onlyOne(), saved: installed(t)})
	kept := d.win.Now()
	d = open(t, setup{world: onlyOne(), saved: kept})
	d.columns(t, "再打开", false, true)
	d.second(t)
	d.columns(t, "有了第二个目标", true, true)
}

// 打开过以后收不收由你：收起了记住，再有新目标也不弹开。
func TestOnceOpenedTheSidebarIsYours(t *testing.T) {
	d := open(t, setup{world: onlyOne(), saved: installed(t)})
	d.second(t)
	d.press(ui.Cmd|ui.Alt, ui.KeyS)
	d.columns(t, "收起", false, true)
	d = open(t, setup{world: d.world, saved: d.win.Now()})
	d.columns(t, "再打开", false, true)
	d.second(t)
	d.columns(t, "第三个目标", false, true)
}

// 自己打开也照窄窗口的规矩：屏幕放得下就撑宽，放不下就收起右栏，哪一栏都不盖在对话上。
func TestTheSidebarOpensByItselfWithoutCoveringTheTalk(t *testing.T) {
	const narrow = 900
	for _, c := range []struct {
		name  string
		most  float32
		right bool
	}{{"屏幕够宽", 1440, true}, {"屏幕就这么宽", narrow, false}} {
		var asked []float32
		wide := float32(narrow)
		d := openWith(t, setup{w: narrow, h: theme.WindowHeight, world: onlyOne(), saved: installed(t)}, func(w *app.Window) {
			w.Grow = func(need float32) float32 {
				asked = append(asked, need)
				wide = max(wide, min(need, c.most))
				return wide
			}
		})
		d.world.Propose()
		d.Advance(time.Second)
		d.tap(t, "创建")
		d.Resize(wide, theme.WindowHeight)
		d.Advance(settle)
		d.Advance(settle)
		d.columns(t, c.name, true, c.right)
		if len(asked) != 1 || asked[0] != bothFit {
			t.Errorf("%s：要的宽是 %v，应当是 %v", c.name, asked, bothFit)
		}
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleTextField && a.Bounds.Y > theme.WindowHeight/2 && a.UnclippedBounds.X < theme.SidebarWidth {
				t.Errorf("%s：输入框在 %v，左栏压着它", c.name, a.UnclippedBounds.X)
			}
		}
		d.Close()
	}
}

// 存过窗口样子的照旧，左栏开着还是开着。
func TestAKeptWindowIsLeftAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	if err := (app.Saved{}).Save(path); err != nil {
		t.Fatal(err)
	}
	saved, err := app.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	d := open(t, setup{world: onlyOne(), saved: saved})
	d.columns(t, "只有小鲸", true, true)
}
