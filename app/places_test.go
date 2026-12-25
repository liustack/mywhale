package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/tasks"
)

// found 是搜索面板里从上到下的一行行，组的标题也在。
func (d *desk) found(t *testing.T, q string) []string {
	t.Helper()
	d.press(ui.Cmd, ui.KeyK)
	d.Type(q)
	d.Advance(time.Second)
	var out []string
	in := ui.Rect{}
	for _, a := range d.AccessAll() {
		if a.Name == "结果" {
			in = a.Bounds
		}
	}
	for _, a := range d.AccessAll() {
		if (a.Role == ui.RoleListItem || a.Role == ui.RoleHeading) && a.Bounds.X >= in.X && a.Bounds.X+a.Bounds.W <= in.X+in.W && a.Bounds.Y >= in.Y-1 && a.Bounds.Y < in.Y+in.H {
			out = append(out, a.Name)
		}
	}
	return out
}

// 搜索找得到文件、长活、例行任务、技能和记忆，每一样点了都到得了地方。
func TestJumpFindsEverything(t *testing.T) {
	has := func(rows []string, start string) bool {
		return slices.ContainsFunc(rows, func(s string) bool { return strings.HasPrefix(s, start) })
	}
	at := app.Pane("")
	item := int64(0)
	for _, c := range []struct {
		q, row string
		there  func(d *desk) bool
	}{
		{"1.4.md", "发布说明-1.4.md", func(d *desk) bool { return slices.Contains(d.world.Opened(), 801) }},
		{"归类", "把一年的构建日志按失败原因归类", func(d *desk) bool {
			return strings.HasPrefix(d.title(t), "守夜人") && d.HasText("读 2026-01 到 2026-08 的 212 份日志")
		}},
		{"夜里的构建", "看夜里的构建", func(d *desk) bool { return strings.HasPrefix(d.title(t), "守夜人") && d.HasText("要它做的") }},
		{"没有这个词", "", nil},
		{"对账", "对账，", func(d *desk) bool { return at == app.PaneSkills && item == 1003 }},
		{"感叹号", "文案不用感叹号", func(d *desk) bool {
			return strings.HasPrefix(d.title(t), "写手") && d.HasText("「别用感叹号，看着累。」")
		}},
	} {
		d := open(t, setup{})
		d.win.Settings = func(p app.Pane, id int64) { at, item = p, id }
		rows := d.found(t, c.q)
		if c.there == nil {
			if !d.HasText("没找到") {
				t.Errorf("搜「%s」出了 %q", c.q, rows)
			}
			continue
		}
		if !has(rows, c.row) {
			t.Errorf("搜「%s」没有「%s」：%q", c.q, c.row, rows)
			continue
		}
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleListItem && strings.HasPrefix(a.Name, c.row) {
				d.ClickAt(center(a.Bounds))
				break
			}
		}
		d.Advance(time.Second)
		if !c.there(d) {
			t.Errorf("点了「%s」没到地方，在 %q，设置停在「%s」%d", c.row, d.title(t), at, item)
		}
	}
	d := open(t, setup{history: 40})
	rows := d.found(t, "发布")
	at1 := func(start string) int {
		return slices.IndexFunc(rows, func(s string) bool { return strings.HasPrefix(s, start) })
	}
	if f, w, s := at1("发布说明-1.4.md"), at1("写 1.4 发布说明"), at1("说过的话"); f < 0 || w < f || s < w {
		t.Errorf("次序是 %q", rows)
	}
}

// 左栏、胶囊和搜索里，一头鲸鱼说的是同一句。
func TestOneLineEverywhere(t *testing.T) {
	for _, c := range []struct {
		whale int64
		name  string
		line  string
	}{
		{fake.Main, "小鲸", "等你回答：旧版本支持到什么时候，发布说明里怎么写？"},
		{fake.Keeper, "守夜人", "等你批准：删掉 30 天前的构建缓存"},
		{fake.Scout, "资料员", "在读第 14 篇论文"},
		{fake.Linguist, "译员", "说做完了，文件没核对上"},
	} {
		d := open(t, setup{saved: app.Saved{Whale: c.whale}})
		if got := d.title(t); !strings.HasPrefix(got, c.name+"，"+c.line) {
			t.Errorf("胶囊写的是 %q，应当有「%s」", got, c.line)
		}
		if _, ok := d.starts(c.name + "，"); !ok || !d.HasText(c.line) {
			t.Errorf("左栏没写「%s」", c.line)
		}
		if rows := d.found(t, c.name); !slices.ContainsFunc(rows, func(s string) bool { return strings.Contains(s, c.line) }) {
			t.Errorf("搜索里是 %q", rows)
		}
	}
	d := open(t, setup{saved: app.Saved{Whale: fake.Linguist}})
	d.world.Work(fake.TaskClaimed, func(k *tasks.Task) { k.Evidence[0].Verified = true })
	d.Advance(time.Second)
	if d.HasText("说做完了，文件没核对上") || !d.HasText("README 的英文版译好了") {
		t.Error("核对上了，应当说它自己那句")
	}
}
