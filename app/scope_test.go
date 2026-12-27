package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// scoped 把搜索的一格换成 item，用键盘：Tab 走到那一格，空格打开菜单。
func (d *desk) scoped(t *testing.T, name, item string) {
	t.Helper()
	at := func() bool {
		a, ok := d.starts(name)
		return ok && a.Focused
	}
	for range 4 {
		if at() {
			break
		}
		d.press(0, ui.KeyTab)
	}
	if !at() {
		t.Fatalf("Tab 走不到「%s」", name)
	}
	d.press(0, ui.KeySpace)
	if err := d.ChooseMenuItem(item); err != nil {
		t.Fatalf("%v：%q", err, d.Menu())
	}
	d.Advance(time.Second)
}

// hits 是搜索面板里此刻的一行行，组的标题也在。
func (d *desk) hits() (out []string) {
	in := ui.Rect{}
	for _, a := range d.AccessAll() {
		if a.Name == locales.JumpResults() {
			in = a.Bounds
		}
	}
	for _, a := range d.AccessAll() {
		if (a.Role == ui.RoleListItem || a.Role == ui.RoleHeading) && a.Bounds.X >= in.X && a.Bounds.X+a.Bounds.W <= in.X+in.W && a.Bounds.Y >= in.Y-1 && a.Bounds.Y < in.Y+in.H && !(a.Role == ui.RoleHeading && slices.Contains(out, a.Name)) { // 钉在顶上的那一组，标题有两份
			out = append(out, a.Name)
		}
	}
	return out
}

func has(rows []string, start string) bool {
	return slices.ContainsFunc(rows, func(s string) bool { return strings.HasPrefix(s, start) })
}

// 打了字才有那一排。三格都能单独用，也能一起用，挑完焦点回到输入框接着打字。
func TestASearchIsNarrowed(t *testing.T) {
	d := open(t, setup{history: 40})
	d.press(ui.Cmd, ui.KeyK)
	if _, ok := d.starts(locales.JumpByKind()); ok {
		t.Error("还没打字就摆出来了")
	}
	d.Type("readme")
	d.Advance(time.Second)
	if rows := d.hits(); !has(rows, "README.en.md") || !has(rows, "把 README 译成英文") || !has(rows, "说过的话") {
		t.Fatalf("没筛的时候是 %q", rows)
	}
	if _, ok := d.starts(locales.JumpClear()); ok {
		t.Error("没筛就有「清除」")
	}

	d.scoped(t, locales.JumpByKind(), locales.JumpKindThreads())
	if rows := d.hits(); len(rows) != 2 || !has(rows, locales.JumpKindThreads()) || !has(rows, "把 README 译成英文") {
		t.Errorf("只要支线，出来的是 %q", rows)
	}
	d.scoped(t, locales.JumpByKind(), locales.JumpGroupSaid())
	if rows := d.hits(); has(rows, "README.en.md") || has(rows, "把 README 译成英文") || len(rows) < 2 {
		t.Errorf("只要说过的话，出来的是 %q", rows)
	}
	d.scoped(t, locales.JumpByWhale(), "练口语")
	if rows := d.hits(); len(rows) != 0 || !d.HasText(locales.CommonNotFound()) {
		t.Errorf("练口语里没人说过 README，出来的是 %q", rows)
	}
	d.scoped(t, locales.JumpByWhale(), "小鲸")
	if rows := d.hits(); len(rows) < 2 {
		t.Errorf("小鲸那里说过，出来的是 %q", rows)
	}

	// 焦点已经回到输入框，接着打的字进的是它
	d.Type("没有这个词")
	d.Advance(time.Second)
	if !d.HasText(locales.CommonNotFound()) {
		t.Error("挑完以后打的字没进输入框")
	}
	d.press(0, ui.KeyEscape)
	d.press(ui.Cmd, ui.KeyK)
	d.Type("readme")
	d.Advance(time.Second)
	if rows := d.hits(); !has(rows, "README.en.md") || !has(rows, "把 README 译成英文") {
		t.Errorf("关了再开，还筛着：%q", rows)
	}
	d.scoped(t, locales.JumpByKind(), locales.JumpKindSkills())
	d.click(t, locales.JumpClear())
	if rows := d.hits(); !has(rows, "README.en.md") {
		t.Errorf("清除了还筛着：%q", rows)
	}
	d.tidy(t)
}

// 每一样都看自己的日子：话是说的那天，产物是交的那天，支线是做着的那几天，自动化是上一次做的那天，
// 技能是改的那天，记忆是记下的那天。没有日子的，限了时间就不出来。
func TestASearchIsNarrowedByDate(t *testing.T) {
	look := func(q, kind, when string) []string {
		d := open(t, setup{history: 40})
		d.press(ui.Cmd, ui.KeyK)
		d.Type(q)
		d.Advance(time.Second)
		d.scoped(t, locales.JumpByKind(), kind)
		d.scoped(t, locales.JumpByTime(), when)
		return d.hits()
	}
	today, week, month, old := locales.JumpTimeToday(), locales.JumpTimeDays(7), locales.JumpTimeDays(30), locales.JumpTimeBefore(30)
	for _, c := range []struct {
		q, kind, when string
		in, out       []string
	}{
		{"md", locales.JumpKindFiles(), today, []string{"README.en.md"}, []string{"催问邮件.md", "会议记录"}},
		{"md", locales.JumpKindFiles(), week, []string{"README.en.md", "催问邮件.md", "五天行程.md"}, []string{"会议记录", "接口说明"}},
		{"md", locales.JumpKindFiles(), month, []string{"README.en.md", "会议记录"}, []string{"接口说明"}},
		{"md", locales.JumpKindFiles(), old, []string{"接口说明"}, []string{"README.en.md", "会议记录"}},
		{"readme", locales.JumpKindThreads(), today, []string{"把 README 译成英文"}, nil},
		{"readme", locales.JumpKindThreads(), old, nil, []string{"把 README 译成英文"}},
		{"构建", locales.JumpKindRoutines(), week, []string{"跑一遍构建"}, nil},
		{"构建", locales.JumpKindRoutines(), old, nil, []string{"跑一遍构建"}},
		{"护照", locales.JumpKindRoutines(), month, nil, []string{"带上护照"}}, // 还没做过
		{"readme", locales.JumpGroupSaid(), old, nil, []string{"README"}},
	} {
		rows := look(c.q, c.kind, c.when)
		for _, w := range c.in {
			if !has(rows, w) {
				t.Errorf("「%s」%s %s 里没有 %s：%q", c.q, c.kind, c.when, w, rows)
			}
		}
		for _, w := range c.out {
			if has(rows, w) {
				t.Errorf("「%s」%s %s 里不该有 %s：%q", c.q, c.kind, c.when, w, rows)
			}
		}
	}
}

// 限了鲸鱼，技能只列它有的。别的几组去处（鲸鱼、命令、连接器）不是找到的东西，一筛就不出来。
func TestNarrowingLeavesOutPlacesToGo(t *testing.T) {
	d := open(t, setup{})
	d.press(ui.Cmd, ui.KeyK)
	d.Type("对账")
	d.Advance(time.Second)
	if rows := d.hits(); !has(rows, "每月对账") {
		t.Fatalf("没筛的时候没有那头鲸鱼：%q", rows)
	}
	on := map[string]bool{}
	for _, u := range d.world.Services().Skills.OfWhale(fake.Tokyo).Uses {
		for _, k := range d.world.Services().Skills.Skills() {
			if k.ID == u.Skill {
				on[k.Title] = u.State != "off" && u.State != ""
			}
		}
	}
	d.scoped(t, locales.JumpByWhale(), "东京之行")
	rows := d.hits()
	if has(rows, "每月对账") || has(rows, locales.JumpGroupCommands()) {
		t.Errorf("筛了还列着去处：%q", rows)
	}
	for title, ok := range on {
		if strings.Contains(title, "对账") && has(rows, title) != ok {
			t.Errorf("东京之行有没有「%s」是 %v，列出来的是 %q", title, ok, rows)
		}
	}
}

// 只要一样东西时，不再只给四条。
func TestOneKindShowsMoreThanAFew(t *testing.T) {
	d := open(t, setup{})
	d.press(ui.Cmd, ui.KeyK)
	d.Type("m")
	d.Advance(time.Second)
	d.scoped(t, locales.JumpByKind(), locales.JumpKindFiles())
	n := 0
	for _, k := range d.world.Services().Whales.Whales() {
		n += len(d.world.Services().Artifacts.Search(k.ID, "m"))
	}
	if rows := d.hits(); n < 6 || len(rows) != min(n+1, theme.JumpRows+1) { // 一屏十行，外加钉住的标题
		t.Errorf("有 %d 个产物，列出来 %d 行：%q", n, len(rows), rows)
	}
}

func TestShootScopes(t *testing.T) {
	for _, tag := range apptest.Languages {
		t.Run(tag, func(t *testing.T) {
			apptest.In(t, tag)
			for look, dark := range map[string]bool{"light": false, "dark": true} {
				d := open(t, setup{dark: dark, lang: tag, history: 40, saved: app.Saved{Whale: fake.Main}})
				d.press(ui.Cmd, ui.KeyK)
				d.shoot(t, "search-1-empty-"+look+"-"+tag)
				d.Type("readme")
				d.Advance(time.Second)
				d.shoot(t, "search-2-typed-"+look+"-"+tag)
				d.scoped(t, locales.JumpByKind(), locales.JumpGroupSaid())
				d.scoped(t, locales.JumpByWhale(), "小鲸")
				d.scoped(t, locales.JumpByTime(), locales.JumpTimeDays(30))
				d.shoot(t, "search-3-narrowed-"+look+"-"+tag)
				d.scoped(t, locales.JumpByWhale(), "练口语")
				d.press(0, ui.KeyTab)
				d.shoot(t, "search-4-none-"+look+"-"+tag)
			}
		})
	}
}

// 名字再长也只缩它那一格，「清除」不被挤出面板。
func TestALongNameKeepsTheScopesInThePanel(t *testing.T) {
	for _, tag := range apptest.Languages {
		t.Run(tag, func(t *testing.T) {
			apptest.In(t, tag)
			d := open(t, setup{lang: tag})
			const name = "把去年十二月到今年三月的全部旧合同按客户重新归档并核对签字页"
			if err := d.world.Services().Whales.Rename(fake.Tokyo, name); err != nil {
				t.Fatal(err)
			}
			d.press(ui.Cmd, ui.KeyK)
			d.Type("md")
			d.Advance(time.Second)
			d.scoped(t, locales.JumpByWhale(), name)
			d.scoped(t, locales.JumpByTime(), locales.JumpTimeBefore(30))
			d.shoot(t, "search-5-long-name-"+tag)
			clear, ok := d.starts(locales.JumpClear())
			when, _ := d.starts(locales.JumpByTime())
			panel := (theme.WindowWidth + theme.JumpWidth) / 2
			if !ok || clear.Bounds.X+clear.Bounds.W > panel || when.Bounds.X+when.Bounds.W > clear.Bounds.X {
				t.Errorf("「清除」在 %v，时间那格在 %v，面板右边在 %v", clear.Bounds, when.Bounds, panel)
			}
		})
	}
}
