package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
)

// TestTourLeaves 拍右栏里推进来的每一页，和它们带出来的小窗口，给人看。
func TestTourLeaves(t *testing.T) {
	tour(t, func(tag string, at func(whale int64, w float32) *desk) {
		d := at(fake.Main, 0)
		d.Scroll(ui.Point{X: 620, Y: 420}, 0, -700)
		d.Advance(time.Second)
		d.shoot(t, "thread-0-rows"+tag)
		d.tap(t, "消息串，4 条回复")
		d.shoot(t, "thread-1-open"+tag)

		d.Type("那电池供电的也写上？")
		d.Key(0, ui.KeyEnter)
		d.step(30)
		d.Advance(300 * time.Millisecond)
		d.shoot(t, "thread-2-busy"+tag)
		d.command(t, "stop")
		d.Advance(300 * time.Millisecond)
		d.shoot(t, "thread-3-stopping"+tag)
		d = at(fake.Main, 0)
		d.world.AskAside(fake.Main)
		d.Advance(time.Second)
		d.shoot(t, "thread-7-waits"+tag)
		d.tap(t, "读完了。README 里")
		d.shoot(t, "thread-8-asks"+tag)
		d = at(fake.Release, 0)
		d.command(t, "aside")
		d.Advance(time.Second)
		d.shoot(t, "thread-4-new"+tag)
		d = at(fake.Main, 1720)
		d.press(ui.Cmd|ui.Alt, ui.KeyI)
		d.command(t, "aside")
		d.Advance(time.Second)
		d.shoot(t, "thread-5-wide"+tag)
		d = at(fake.Main, 900)
		d.command(t, "aside")
		d.Advance(time.Second)
		d.shoot(t, "thread-6-narrow"+tag)
		d = at(fake.Tokyo, 0)
		d.shoot(t, "task-talk-0-card"+tag)
		d.ClickAt(d.named(ui.RoleButton, "看经过")[1])
		d.Advance(time.Second)
		d.shoot(t, "task-talk-1-open"+tag)
		d = at(fake.Practice, 0)
		d.shoot(t, "files-in-talk"+tag)
		d = at(fake.Main, 0)
		d.press(ui.Cmd|ui.Shift, ui.KeyI)
		d.shoot(t, "inbox"+tag)
		d = at(fake.Newborn, 0)
		d.shoot(t, "newborn"+tag)

		d = at(fake.Main, 0)
		d.Scroll(ui.Point{X: 1100, Y: 420}, 0, 900)
		d.Advance(time.Second)
		d.shoot(t, "column-below"+tag)
		d = at(fake.Main, 0)
		d.tap(t, "写日报")
		d.shoot(t, "chore-page"+tag)
		d.tap(t, "编辑…")
		d.shoot(t, "chore-edit"+tag)
		d.tap(t, "什么时候")
		if err := d.ChooseMenuItem("每周"); err != nil {
			t.Fatal(err)
		}
		d.Advance(time.Second)
		d.shoot(t, "chore-edit-weekly"+tag)
		d.tap(t, "什么时候")
		if err := d.ChooseMenuItem("文件夹里有变化"); err != nil {
			t.Fatal(err)
		}
		d.Advance(time.Second)
		d.tap(t, "选文件夹…")
		d.until(t, "选好文件夹", func() bool { return d.HasText("换一个…") })
		d.MoveTo(ui.Point{X: 5, Y: 400}) // 鼠标让开，不然拍到的是提示
		d.Advance(time.Second)
		d.shoot(t, "chore-edit-folder"+tag)
		d.press(0, ui.KeyEscape)
		d.tap(t, "删掉例行任务…")
		d.shoot(t, "chore-delete"+tag)
		d = at(fake.Builds, 0)
		d.shoot(t, "chore-column"+tag)
		d.tap(t, "Dependency Digest")
		d.shoot(t, "chore-page-long"+tag)

		d = at(fake.Main, 0)
		d.tap(t, "全部 7 个")
		d.shoot(t, "files-page"+tag)
		d.Type("预算")
		d.Advance(time.Second)
		d.shoot(t, "files-found"+tag)

		d = at(fake.Main, 0)
		d.command(t, "learn")
		d.Advance(time.Second)
		d.shoot(t, "skill-ask"+tag)
		d.tap(t, "让它写")
		d.shoot(t, "skill-writing"+tag)
		d.step(80)
		d.Advance(time.Second)
		d.shoot(t, "skill-draft"+tag)
		d.tap(t, "编辑…")
		d.shoot(t, "skill-fix"+tag)
		d = at(fake.Release, 0)
		d.command(t, "learn")
		d.Advance(time.Second)
		d.tap(t, "写成")
		if err := d.ChooseMenuItem("改进「周报」"); err != nil {
			t.Fatal(err)
		}
		d.tap(t, "让它写")
		d.step(80)
		d.Advance(time.Second)
		d.shoot(t, "skill-improve"+tag)
	})
}

func tour(t *testing.T, fn func(tag string, at func(whale int64, w float32) *desk)) {
	t.Helper()
	if shots() == "" {
		t.Skip("要看图才跑")
	}
	for _, dark := range []bool{false, true} {
		tag := map[bool]string{false: "-light", true: "-dark"}[dark]
		fn(tag, func(whale int64, w float32) *desk {
			return open(t, setup{dark: dark, w: w, h: 820, history: 60, saved: app.Saved{Whale: whale}})
		})
	}
}

// tap 按名字头几个字找到一样能点的，点它的正中。
func (d *desk) tap(t testing.TB, name string) {
	t.Helper()
	a, ok := d.starts(name)
	if !ok {
		var all []string
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleButton {
				all = append(all, a.Name)
			}
		}
		t.Fatalf("没有「%s」，有的是 %s", name, strings.Join(all, "\n"))
	}
	d.ClickAt(center(a.Bounds))
	d.Advance(time.Second)
}
