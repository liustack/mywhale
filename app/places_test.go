package app_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/theme"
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

// 搜索找得到文件、后台任务、例行任务、技能和记忆，每一样点了都到得了地方。
func TestJumpFindsEverything(t *testing.T) {
	has := func(rows []string, start string) bool {
		return slices.ContainsFunc(rows, func(s string) bool { return strings.HasPrefix(s, start) })
	}
	item, looked := int64(0), ""
	for _, c := range []struct {
		q, row string
		there  func(d *desk) bool
	}{
		{"en.md", "README.en.md", func(d *desk) bool { return filepath.Base(looked) == "README.en.md" }},
		{"归类", "把一年的构建日志按失败原因归类", func(d *desk) bool { // 推进来任务那一页
			head, _ := d.workHead()
			return head.Name == "把一年的构建日志按失败原因归类" && d.HasText("中断了：到上限了")
		}},
		{"跑一遍", "跑一遍构建", func(d *desk) bool {
			return strings.HasPrefix(d.title(t), "夜里的构建") && d.HasText("要它做的")
		}},
		{"看完 13", "看完 13 家", func(d *desk) bool { // 任务经过里的话，推进来任务那一页
			head, _ := d.workHead()
			return head.Name == survey && d.HasText("看完 13 家")
		}},
		{"没有这个词", "", nil},
		{"对账", "对账，", func(d *desk) bool { return item == 1003 }},
		{"账本", "账本，", func(d *desk) bool { return item == 1103 }},
		{"浏览器", "浏览器，", func(d *desk) bool { return item == connectors.BrowserID }},
		{"操作", "操作电脑，", func(d *desk) bool { return item == connectors.ComputerID }},
		{"感叹号", "公告不用感叹号", func(d *desk) bool {
			return strings.HasPrefix(d.title(t), "1.4 发版") && d.HasText("「别用感叹号，看着累。」")
		}},
	} {
		d := open(t, setup{})
		d.win.Peek.Show = func(paths []string, at int, _ func(int) (ui.Rect, bool)) error { looked = paths[at]; return nil }
		d.win.Skills = func(at skills.At) { item = at.ID }
		d.win.Connectors = func(at connectors.At) { item = at.ID }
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
		d.tidy(t)
		if !c.there(d) {
			t.Errorf("点了「%s」没到地方，在 %q，技能停在第 %d 个", c.row, d.title(t), item)
		}
	}
	d := open(t, setup{history: 40})
	rows := d.found(t, "README")
	at1 := func(start string) int {
		return slices.IndexFunc(rows, func(s string) bool { return strings.HasPrefix(s, start) })
	}
	if f, w, s := at1("README.en.md"), at1("把 README 译成英文"), at1("说过的话"); f < 0 || w < f || s < w {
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
		{fake.Main, "小鲸", "等你回答：旧版本支持到什么时候，README 里怎么写？"},
		{fake.Builds, "夜里的构建", "等你批准：删掉 30 天前的构建缓存"},
		{fake.Tokyo, "东京之行", "在看第 14 家酒店"},
		{fake.Practice, "练口语", "它说做完了，文件没核对上"},
	} {
		d := open(t, setup{saved: app.Saved{Whale: c.whale}})
		if got := d.title(t); !strings.HasPrefix(got, c.name+"，"+c.line) {
			t.Errorf("胶囊写的是 %q，应当有「%s」", got, c.line)
		}
		if !slices.ContainsFunc(d.AccessAll(), func(a ui.AccessInfo) bool {
			return a.Bounds.X < theme.SidebarWidth && strings.HasPrefix(a.Name, c.name) && strings.HasSuffix(a.Name, c.line)
		}) {
			t.Errorf("左栏没写「%s」", c.line)
		}
		if rows := d.found(t, c.name); !slices.ContainsFunc(rows, func(s string) bool { return strings.Contains(s, c.line) }) {
			t.Errorf("搜索里是 %q", rows)
		}
	}
	d := open(t, setup{saved: app.Saved{Whale: fake.Practice}})
	d.world.Work(fake.TaskClaimed, func(k *tasks.Task) { k.Evidence[0].Verified = true })
	d.Advance(time.Second)
	if d.HasText("它说做完了，文件没核对上") || !d.HasText("错句本整理好了") {
		t.Error("核对上了，应当说它自己那句")
	}
}
