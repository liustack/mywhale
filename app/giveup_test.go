package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/theme"
)

// nightly 是夜里跑构建那一件，这会儿的样子。
func nightly(t *testing.T, d *desk) routines.Routine {
	t.Helper()
	all := d.world.Services().Routines.Routines(fake.Builds)
	i := slices.IndexFunc(all, func(r routines.Routine) bool { return r.Title == "跑一遍构建" })
	if i < 0 {
		t.Fatal("没有这件例行任务")
	}
	return all[i]
}

// 停用了的例行任务在「等你处理」里只有一张卡：最后一次怎么了，从什么时候起、几次。
func TestAStoppedRoutineWaitsInTheInbox(t *testing.T) {
	d := calm(t, setup{}, fake.Main)
	d.world.GiveUp()
	d.press(ui.Cmd|ui.Shift, ui.KeyI)
	for _, want := range []string{"「跑一遍构建」已停用", "没做成：代码仓库要重新登录", "启用", "去看看"} {
		if !d.HasText(want) {
			t.Errorf("卡片上没有「%s」：%q", want, d.Texts())
		}
	}
	all := strings.Join(d.Texts(), "\n")
	if strings.Count(all, "连着 3 次没做成") != 1 || strings.Contains(all, "等你批准：「") {
		t.Errorf("卡片说的不对：%q", all)
	}
	if err := d.Click("启用"); err != nil {
		t.Fatal(err)
	}
	d.Advance(2 * time.Second)
	if nightly(t, d).Paused || d.HasText("「跑一遍构建」已停用") {
		t.Errorf("点了启用，还停着：%v，窗口里是 %q", nightly(t, d).Paused, d.Texts())
	}
}

// 去看看只是去看，什么都没定。
func TestLookingAtAStoppedRoutineDecidesNothing(t *testing.T) {
	d := calm(t, setup{}, fake.Main)
	had := len(d.world.Services().Pending.Items())
	d.world.GiveUp()
	d.press(ui.Cmd|ui.Shift, ui.KeyI)
	if err := d.Click("去看看"); err != nil {
		t.Fatal(err)
	}
	d.Advance(2 * time.Second)
	if !strings.Contains(d.title(t), d.win.Roster.Peek(fake.Builds).Name) {
		t.Errorf("停在「%s」", d.title(t))
	}
	open := slices.ContainsFunc(d.AccessAll(), func(a ui.AccessInfo) bool {
		return a.Role == ui.RoleSwitch && a.Name == "跑一遍构建" && a.Bounds.X > theme.WindowWidth-theme.InspectorWidth
	})
	if !open {
		t.Errorf("右栏应当开着它的详情：%q", d.Texts())
	}
	if !nightly(t, d).Paused || len(d.world.Services().Pending.Items()) != had+1 {
		t.Error("只是去看，却当成定了")
	}
}
