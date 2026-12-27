package app_test

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/theme"
)

// TestTourTasks 拍支线的三层：对话里那一行连着右栏，和每一种样子的支线那一页，浅色深色各一套。
// 设了 MYWHALE_SHOTS 才跑。
func TestTourTasks(t *testing.T) {
	if os.Getenv("MYWHALE_SHOTS") == "" {
		t.Skip("要看图才跑")
	}
	type page struct {
		name  string
		whale int64
		task  int64
		dress func(k *tasks.Task)
	}
	pages := []page{
		{"running", fake.Tokyo, fake.TaskSurvey, nil},
		{"behind", fake.Tokyo, fake.TaskSurvey, func(k *tasks.Task) {
			k.Folder, k.Behind, k.Doing = "/Users/me/项目/东京之行", "把 Tokyo Metro 和 JR East 2027 春季时刻表整站下载下来", ""
		}},
		{"copy", fake.Tokyo, fake.TaskSurvey, func(k *tasks.Task) {
			k.Folder, k.Copy, k.Branch = "/Users/me/项目/东京之行", "/Users/Shared/mywhale/k3f9/copies/501", "mywhale/task-501-k3f9"
		}},
		{"asking", fake.Builds, fake.TaskAsking, nil},
		{"checked", fake.Main, fake.TaskReadme, nil},
		{"claimed", fake.Practice, fake.TaskClaimed, nil},
		{"failed", fake.Accounts, fake.TaskFailed, nil},
		{"interrupted", fake.Builds, fake.TaskSpent, nil},
		{"stopped", fake.Main, fake.TaskStopped, nil},
		{"stuck", fake.Tokyo, fake.TaskStuck, nil},
	}
	for _, dark := range []bool{false, true} {
		tag := map[bool]string{false: "-light", true: "-dark"}[dark]
		for _, whale := range []int64{fake.Builds, fake.Main, fake.Tokyo} {
			d := open(t, setup{dark: dark, still: true, saved: app.Saved{Whale: whale}})
			d.Advance(settle)
			d.shoot(t, "3-chat-and-inspector-"+map[int64]string{fake.Builds: "builds", fake.Main: "main", fake.Tokyo: "tokyo"}[whale]+tag)
		}
		for _, p := range pages {
			world := fake.New(func() time.Time { return noon }, 0)
			if p.dress != nil {
				world.Work(p.task, p.dress)
			}
			d := open(t, setup{world: world, dark: dark, still: true, saved: app.Saved{Whale: p.whale}})
			k, _ := world.Services().Tasks.Task(p.task)
			d.opens(t, k)
			d.shoot(t, "2-page-"+p.name+tag)
		}
	}
}

// opens 点对话里那条支线的一行，推进来它自己的那一页。对话里没有那一行的，点右栏里的。
func (d *desk) opens(t *testing.T, k tasks.Task) {
	t.Helper()
	name := kit.Say(k.Title, tasks.Where(k), tasks.Status(k))
	for range 40 {
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleButton && a.Name == name && a.Bounds.X < theme.WindowWidth-theme.InspectorWidth && a.Bounds.Y > theme.BarHeight && a.Bounds.H > 0 {
				d.ClickAt(center(a.Bounds))
				d.Advance(settle)
				return
			}
		}
		d.Scroll(ui.Point{X: 620, Y: 420}, 0, -600) // 往上翻，旧的在上面
		d.Advance(time.Second)
	}
	if all, ok := d.starts("全部 "); ok { // 对话里没有它那一行的，从右栏里收起来的那些里点
		d.ClickAt(center(all.Bounds))
		d.Advance(settle)
	}
	if at := d.named(ui.RoleButton, name); len(at) > 0 {
		d.ClickAt(at[0])
		d.Advance(settle)
		return
	}
	t.Fatalf("对话里和右栏里都没有「%s」", name)
}
