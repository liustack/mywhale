package app_test

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// skillsIn 开着技能窗口。
func skillsIn(t testing.TB, o prefsSetup) *drawer {
	t.Helper()
	o = o.filled()
	d := &drawer{desk: desk{world: o.world}}
	d.skills = app.NewSkillsWindow(o.world.Services(), o.text)
	d.mount(t, o, d.skills.View, theme.LibraryWidth, cmp.Or(o.h, theme.LibraryHeight))
	return d
}

// row 是左边那一列里名字以 name 开头的一行。
func (d *drawer) row(t testing.TB, name string) ui.AccessInfo {
	t.Helper()
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleListItem && strings.HasPrefix(a.Name, name) {
			return a
		}
	}
	t.Fatalf("左边没有「%s」：%q", name, d.Texts())
	return ui.AccessInfo{}
}

// pick 点左边的一行。
func (d *drawer) pick(t testing.TB, name string) {
	t.Helper()
	d.ClickAt(center(d.row(t, name).Bounds))
	d.Advance(settle)
}

// who 是「谁能用」那一格写着的字。
func (d *drawer) who(t *testing.T) string {
	t.Helper()
	for _, a := range d.AccessAll() {
		if words, ok := strings.CutPrefix(a.Name, "谁能用，"); ok {
			return words
		}
	}
	t.Fatalf("没有「谁能用」：%q", d.Texts())
	return ""
}

// more 打开「更多」，已经开着就不动。有小窗口开着时是小窗口里的那个，它在最后。
func (d *drawer) more(t testing.TB) {
	t.Helper()
	var a ui.AccessInfo
	ok := false
	for _, b := range d.AccessAll() {
		if b.Role == ui.RoleButton && b.Name == locales.CommonMore() {
			a, ok = b, true
		}
	}
	if !ok {
		t.Fatalf("没有「更多」：%q", d.Texts())
	}
	if !a.Expanded {
		d.ClickAt(center(a.Bounds))
		d.Advance(settle)
	}
}

// give 点开「谁能用」，点里面的一项。
func (d *drawer) give(t *testing.T, item string) {
	t.Helper()
	d.do(t, "谁能用，"+d.who(t))
	if err := d.ChooseMenuItem(item); err != nil {
		t.Fatalf("%v：%q", err, d.Menu())
	}
	d.Advance(settle)
}

// 一打开就停在头一个上，左边上下键换，右边跟着换。⌘F 去搜，搜不到有话说，右边还是原来那个。
func TestSkillsWindowByKeyboard(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	chosen := func() string {
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleListItem && a.Selected {
				return a.Name
			}
		}
		return ""
	}
	if got := chosen(); !strings.HasPrefix(got, "对账") || !d.HasText("核对账单和流水时用") || !d.HasText("按日期排好两边。") {
		t.Errorf("一打开选中的是「%s」，窗口里是 %q", got, d.Texts())
	}
	d.Key(0, ui.KeyDown)
	d.Advance(settle)
	if got := chosen(); !strings.HasPrefix(got, "发布前检查，准备发新版本之前用，没生效") || !d.HasText("跑一遍 make check。") {
		t.Errorf("往下一个，选中的是「%s」，窗口里是 %q", got, d.Texts())
	}
	d.Key(ui.Cmd, ui.KeyF)
	d.Type("报销")
	d.Advance(settle)
	if !d.HasText("没有提到「报销」的技能") || !d.HasText("跑一遍 make check。") {
		t.Errorf("搜不到，窗口里是 %q", d.Texts())
	}
	d.tidy(t)
}

// 从别处点一个技能进来，一次就停在它上面，窗口开没开过都一样，搜着别的也看得见它。
func TestSkillsWindowOpensAtTheOne(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	d.Key(ui.Cmd, ui.KeyF)
	d.Type("对账")
	d.skills.Show(skills.At{ID: 1001})
	d.Advance(settle)
	if !d.row(t, "周报").Selected || !d.HasText("写周报或者汇总一周进展时用") {
		t.Errorf("没停在周报：%q", d.Texts())
	}
	world := fake.New(func() time.Time { return noon }, 0)
	v := app.NewSkillsWindow(world.Services(), ui.NewSignal[float32](theme.SizeBody))
	v.Show(skills.At{ID: 1002})
	fresh := &drawer{desk: desk{world: world}, skills: v}
	fresh.mount(t, prefsSetup{}, v.View, theme.LibraryWidth, theme.LibraryHeight)
	if !fresh.row(t, "发布前检查").Selected {
		t.Error("没开过的窗口没停在发布前检查")
	}
	v.Show(skills.At{New: true})
	fresh.Advance(settle)
	if _, ok := fresh.AccessByRole(ui.RoleHeading, "教一件事"); !ok || fresh.asked() {
		t.Errorf("没到教一件事那一页：%q", fresh.Texts())
	}
}

// 谁能用收在「更多」里：给了所有鲸鱼时收着，不是的时候一打开就摊开。里面是一个菜单：所有鲸鱼，
// 一条线，下面一头一项。写的字跟着实情走。
func TestWhoCanUseASkill(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	lib := d.world.Services().Skills
	on := func(whale int64) (on, own bool) {
		all := lib.OfWhale(whale).Uses
		u := all[slices.IndexFunc(all, func(u skills.Use) bool { return u.Skill == 1001 })]
		return u.State != skills.Off, u.Own
	}
	says := func(want string) {
		t.Helper()
		d.after()
		if got := d.who(t); got != want {
			t.Errorf("谁能用写着「%s」，应当是「%s」", got, want)
		}
	}
	d.pick(t, "发布前检查")
	says("3 头鲸鱼")
	d.pick(t, "周报")
	if _, ok := d.starts("谁能用，"); ok {
		t.Errorf("给了所有鲸鱼，谁能用还摊开着：%q", d.Texts())
	}
	d.more(t)
	says("所有鲸鱼")
	d.do(t, "谁能用，所有鲸鱼")
	if items := d.Menu(); len(items) != 2+len(d.world.Services().Whales.Whales()) || items[0] != "所有鲸鱼，包括以后新建的" || items[1] != "-" {
		t.Fatalf("菜单是 %q", items)
	}
	d.CloseMenu()
	if len(slices.DeleteFunc(d.AccessAll(), func(a ui.AccessInfo) bool { return a.Role != ui.RoleSwitch })) != 0 {
		t.Error("技能窗口里还有开关")
	}

	d.give(t, "Podcast")
	says("所有鲸鱼，除了「Podcast」")
	if on, own := on(fake.Newborn); on || !own {
		t.Errorf("去掉 Podcast 以后，它开着 %v，单独设过 %v", on, own)
	}
	d.give(t, "小鲸")
	says("所有鲸鱼，除了 2 头")
	d.give(t, "小鲸")
	says("所有鲸鱼，除了「Podcast」")
	if on, own := on(fake.Main); !on || own {
		t.Errorf("小鲸拨回来以后，开着 %v，单独设过 %v，它应当又跟着大家", on, own)
	}
	d.give(t, "所有鲸鱼，包括以后新建的")
	says("还没给谁")
	d.give(t, "每月对账")
	says("只有「每月对账」")
	d.give(t, "东京之行")
	says("2 头鲸鱼")
	// 单独关过的，拨回所有鲸鱼时照旧关着。
	d.give(t, "所有鲸鱼，包括以后新建的")
	says("所有鲸鱼，除了「Podcast」")
	d.tidy(t)
}

// 有鲸鱼没拿到，写得出是哪一头、为什么，能再试。都拿到了就什么都不写。
func TestASkillSaysWhoMissedIt(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true, h: 900})
	d.pick(t, "发布前检查")
	for _, want := range []string{"在夜里的构建那里没生效", "没装上"} {
		if !d.HasText(want) {
			t.Errorf("没写「%s」：%q", want, d.Texts())
		}
	}
	d.do(t, "看原话")
	if !d.HasText("文件写好了，DeepSeek Harness 没有把它列出来") {
		t.Error("点开看不到原话")
	}
	d.do(t, "再试一次")
	d.after()
	if d.HasText("在夜里的构建那里没生效") || strings.Contains(d.row(t, "发布前检查").Name, "没生效") {
		t.Errorf("拿到了还写着没生效：%q", d.Texts())
	}
	d.pick(t, "周报")
	if d.HasText("没生效：") {
		t.Error("好好的也写着没生效")
	}
}

// 还没写好的草稿和别处来的技能跟在技能后面，各有分组。草稿说是谁在写、写到哪了，
// 没写成的能不要，写好的去对话里那张卡片上收下。搜的时候只搜技能。
func TestSkillsWindowHasDraftsAndStrangers(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true, h: 900})
	var rows []string
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleListItem && a.Bounds.X < theme.LibrarySide {
			rows = append(rows, a.Name)
		}
	}
	want := []string{"对账，核对账单和流水时用", "发布前检查，准备发新版本之前用，没生效", "周报，写周报或者汇总一周进展时用",
		"还没写好的", "写公告的办法，1.4 发版，正在写", "怎么归类错句，练口语，没写成", "别处来的", "old-notes，东京之行"}
	if !slices.Equal(rows, want) {
		t.Errorf("左边是 %q", rows)
	}
	d.pick(t, "old-notes")
	if !d.HasText("在东京之行的技能文件夹里") {
		t.Errorf("别处来的没说在哪：%q", d.Texts())
	}
	d.pick(t, "怎么归类错句")
	if !d.HasText("练口语没写成") || !d.HasText("它没写出来") {
		t.Errorf("没写成的没说为什么：%q", d.Texts())
	}
	d.do(t, "不要了")
	if slices.ContainsFunc(d.world.Services().Skills.Drafts(), func(k skills.Draft) bool { return k.ID == 1052 }) {
		t.Error("不要了还在")
	}

	lib := d.world.Services().Skills
	if err := lib.Ask(fake.Main, 0, 0, "月报", 0); err != nil {
		t.Fatal(err)
	}
	d.step(80)
	d.Advance(settle)
	var shown skills.Draft
	d.skills.Card = func(k skills.Draft) { shown = k }
	d.pick(t, "月报")
	if !d.HasText("小鲸写好了，等你收下") {
		t.Errorf("写好的没说：%q", d.Texts())
	}
	d.do(t, "去对话里看")
	if shown.Hint != "月报" {
		t.Errorf("去看的是 %+v", shown)
	}
	d.Key(ui.Cmd, ui.KeyF)
	d.Type("周报")
	d.Advance(settle)
	if _, ok := d.starts("月报"); ok || d.HasText("别处来的") {
		t.Errorf("搜周报还列着草稿：%q", d.Texts())
	}
	d.tidy(t)
}

// 从右栏点一份草稿过来，停在它上面。
func TestSkillsWindowOpensAtADraft(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	d.skills.Show(skills.At{Draft: 1051})
	d.Advance(settle)
	if !d.row(t, "写公告的办法").Selected || !d.HasText("1.4 发版正在写") {
		t.Errorf("没停在写公告的办法：%q", d.Texts())
	}
}

// 没拿到技能的再试一次，不会顺手把它变成单独设过。
func TestTryingASkillAgainKeepsItWithEveryone(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true, h: 1400})
	lib := d.world.Services().Skills
	if err := errors.Join(lib.SetForEveryone(1002, true), lib.Follow(1002, fake.Builds)); err != nil {
		t.Fatal(err)
	}
	d.pick(t, "发布前检查")
	d.do(t, "再试一次")
	for _, u := range lib.Uses(1002) {
		if u.Whale == fake.Builds && u.Own {
			t.Errorf("再试以后是 %+v", u)
		}
	}
}

// 删技能能撤销，开给谁也照原样。
func TestDeletedSkillComesBackAsItWas(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true, h: 1200})
	lib := d.world.Services().Skills
	on := func(title string) (out []int64) {
		for _, k := range lib.Skills() {
			if k.Title == title {
				for _, u := range lib.Uses(k.ID) {
					if u.State != skills.Off {
						out = append(out, u.Whale)
					}
				}
			}
		}
		return out
	}
	if err := lib.SetForWhale(1001, fake.Tokyo, false); err != nil { // 开给所有，单独关掉一头
		t.Fatal(err)
	}
	for _, title := range []string{"发布前检查", "周报"} {
		was := on(title)
		d.pick(t, title)
		d.do(t, "删掉技能")
		if len(on(title)) != 0 || !d.HasText("删掉了「"+title+"」") {
			t.Fatalf("「%s」没删掉", title)
		}
		if _, ok := d.starts(title + "，"); ok || !slices.ContainsFunc(d.AccessAll(), func(a ui.AccessInfo) bool { return a.Role == ui.RoleListItem && a.Selected }) {
			t.Errorf("删了「%s」，应当停在旁边那一个上：%q", title, d.Texts())
		}
		d.do(t, "撤销")
		if !d.row(t, title).Selected {
			t.Errorf("撤销以后没停在「%s」上", title)
		}
		for _, k := range lib.Skills() {
			for _, u := range lib.Uses(k.ID) {
				if k.Title == "周报" && u.Own != (u.Whale == fake.Tokyo) {
					t.Errorf("周报在 %d 那里单独设过是 %v", u.Whale, u.Own)
				}
			}
		}
		if got := on(title); !slices.Equal(got, was) {
			t.Errorf("「%s」撤销以后开给 %v，原来是 %v", title, got, was)
		}
	}
}

// 技能的一页是一篇，不是一张表：没有栏目名，短名哪里都不露。
func TestASkillReadsAsOnePage(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true, h: 1000})
	d.pick(t, "周报")
	d.more(t)
	for _, no := range []string{"名字", "什么时候用", "怎么做", "短名", "weekly-report"} {
		if d.HasText(no) {
			t.Errorf("页上写着「%s」：%q", no, d.Texts())
		}
	}
	for _, want := range []string{"写周报或者汇总一周进展时用", "先列三件最要紧的事，每件一句话。", "模板.md"} {
		if !d.HasText(want) {
			t.Errorf("页上没有「%s」：%q", want, d.Texts())
		}
	}
}

// 说得出是从哪段对话里存下的，点了回到那里。没有来处的不说，那头鲸鱼删了的也不说，归档了的照说。
func TestASkillSaysWhichChatItIsFrom(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true, h: 1000})
	var at skills.Place
	d.skills.Talk = func(p skills.Place) { at = p }
	d.pick(t, "对账")
	if _, ok := d.starts("从和"); ok {
		t.Errorf("没有来处的也说了：%q", d.Texts())
	}
	d.pick(t, "周报")
	d.do(t, "从和小鲸的对话里存下")
	if at.Whale != fake.Main || at.From == 0 {
		t.Errorf("去的是 %+v", at)
	}
	sv := d.world.Services()
	was, _ := sv.Skills.Text(1001)
	back, err := sv.Skills.Restore(skills.Skill{Everyone: true, From: skills.Place{Whale: fake.Accounts, From: 1, To: 1}}, skills.Text{Name: "x", Title: "月报", When: "月底", Body: was.Body})
	if err != nil {
		t.Fatal(err)
	}
	d.skills.Show(skills.At{ID: back})
	d.after()
	if !d.HasText("从和每月对账的对话里存下") {
		t.Errorf("没说从哪来：%q", d.Texts())
	}
	if err := sv.Whales.Archive(fake.Accounts, false); err != nil {
		t.Fatal(err)
	}
	d.after()
	if !d.HasText("从和每月对账的对话里存下") {
		t.Errorf("归档了就不说了：%q", d.Texts())
	}
	if err := sv.Whales.Delete(fake.Accounts); err != nil {
		t.Fatal(err)
	}
	d.after()
	if _, ok := d.starts("从和"); ok {
		t.Errorf("那头鲸鱼不在了还说：%q", d.Texts())
	}
}

// field 是正能写字的一格里写着什么。
func (d *drawer) field(t *testing.T, name string) string {
	t.Helper()
	a, ok := d.AccessByRole(ui.RoleTextField, name)
	if !ok {
		t.Fatalf("没有能写的「%s」：%q", name, d.Texts())
	}
	return a.Value
}

func (d *drawer) editing() bool {
	_, ok := d.AccessByRole(ui.RoleTextField, "怎么做")
	return ok
}

// 点「编辑」，标题、那一行、做法原地能改，不弹窗。⌘S 存下，短名和随带的文件照原样。
func TestASkillIsEditedInPlace(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true, h: 1000})
	lib := d.world.Services().Skills
	d.pick(t, "周报")
	was, _ := lib.Text(1001)
	d.do(t, "编辑")
	if d.asked() {
		t.Fatalf("弹出了小窗口：%q", d.Texts())
	}
	for name, want := range map[string]string{"名字": was.Title, "什么时候用": was.When, "怎么做": was.Body} {
		if got := d.field(t, name); got != want {
			t.Errorf("「%s」里是 %q，应当是 %q", name, got, want)
		}
	}
	if _, ok := d.AccessByRole(ui.RoleButton, "编辑"); ok {
		t.Error("改着的时候还有「编辑」")
	}
	line, _ := d.AccessByRole(ui.RoleTextField, "什么时候用")
	steps, _ := d.AccessByRole(ui.RoleTextField, "怎么做")
	if line.Bounds.H > theme.Row || steps.Bounds.H < line.Bounds.H*2 {
		t.Errorf("一行字的那一格高 %v，三行的高 %v，应当有几行占几行", line.Bounds.H, steps.Bounds.H)
	}
	d.write(t, "名字", "周报和月报")
	d.write(t, "什么时候用", "写周报或者月报")
	d.Key(0, ui.KeyEnter) // 那一行只能是一行
	d.write(t, "怎么做", "先写结论。\n再写三件事。")
	d.Key(ui.Cmd, ui.KeyS)
	d.Advance(settle)
	if d.editing() || !d.HasText("再写三件事。") || !d.row(t, "周报和月报，写周报或者月报").Selected {
		t.Errorf("存下以后是 %q", d.Texts())
	}
	now, _ := lib.Text(1001)
	if now.Title != "周报和月报" || now.When != "写周报或者月报" || now.Body != "先写结论。\n再写三件事。" || now.Name != was.Name || len(now.Files) != 1 {
		t.Errorf("存成了 %+v", now)
	}
}

// 做法很长也不在小框里滚，写多少占多高，整页跟着光标走。
func TestALongSkillScrollsAsOnePage(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	lib := d.world.Services().Skills
	long, _ := lib.Text(1001)
	long.Body = strings.TrimSpace(strings.Repeat("先写结论，再写三件要紧的事。\n", 80))
	if err := lib.Update(1001, long); err != nil {
		t.Fatal(err)
	}
	d.pick(t, "周报")
	d.do(t, "编辑")
	steps := func() ui.AccessInfo { a, _ := d.AccessByRole(ui.RoleTextField, "怎么做"); return a }
	if a := steps(); a.UnclippedBounds.H < 80*theme.SizeBody || a.Bounds.Y != a.UnclippedBounds.Y {
		t.Errorf("一打开做法在 %v，看得见的是 %v，应当从头看起", a.UnclippedBounds, a.Bounds)
	}
	d.Key(ui.Cmd, ui.KeyDown)
	d.Type("完")
	d.Advance(settle)
	if a := steps(); a.Bounds.Y+a.Bounds.H < a.UnclippedBounds.Y+a.UnclippedBounds.H-theme.SizeBody {
		t.Errorf("光标在末尾，做法到 %v，看得见的只到 %v", a.UnclippedBounds, a.Bounds)
	}
}

// 缺一样就存不了。没改过的，存储只是不改了，不写库。
func TestAnEditHasToBeWhole(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	d.pick(t, "周报")
	d.do(t, "编辑", "存储")
	if d.editing() {
		t.Error("什么都没改，存储以后还在改")
	}
	d.do(t, "编辑")
	d.write(t, "怎么做", "")
	if a, _ := d.AccessByRole(ui.RoleButton, "存储"); !a.Disabled {
		t.Error("做法空着也能存")
	}
	d.Key(ui.Cmd, ui.KeyS)
	d.Advance(settle)
	if !d.editing() {
		t.Error("做法空着按 ⌘S，编辑没了")
	}
}

// Esc 是不改了。写过字的给一条能接着写的提示，什么都没改就什么都不说。
func TestUnsavedSkillCanBePickedUpAgain(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	d.pick(t, "周报")
	d.do(t, "编辑", "取消")
	if d.HasText("接着写") || d.editing() {
		t.Error("什么都没改，也说没存")
	}
	d.do(t, "编辑")
	d.write(t, "名字", "月报")
	d.Key(0, ui.KeyEscape)
	d.Advance(settle)
	if d.HasText("月报") || d.editing() {
		t.Error("没存，列表里已经变了，或者还在改")
	}
	d.pick(t, "对账")
	d.do(t, "接着写")
	if got := d.field(t, "名字"); got != "月报" || !d.row(t, "周报").Selected {
		t.Errorf("接着写，名字里是「%s」", got)
	}
	d.do(t, "存储")
	if !d.HasText("月报") || d.HasText("接着写") {
		t.Error("存下以后，应当看得到新名字，不再说没存")
	}
}

// chosen 报告左边选中的是不是名字以 name 开头的那一行。小窗口开着时左边都够不着，算不是。
func (d *drawer) chosen(name string) bool {
	return slices.ContainsFunc(d.AccessAll(), func(a ui.AccessInfo) bool {
		return a.Role == ui.RoleListItem && a.Selected && strings.HasPrefix(a.Name, name)
	})
}

// 有没存的就要走，先问：去看别的、教一件事、关窗口都一样。取消就还在原处，字也在。
func TestLeavingAnEditAsksFirst(t *testing.T) {
	left := false
	for name, away := range map[string]struct {
		go_  func(t *testing.T, d *drawer)
		gone func(d *drawer) bool
	}{
		"点了别的":  {func(t *testing.T, d *drawer) { d.pick(t, "对账") }, func(d *drawer) bool { return d.chosen("对账") }},
		"从别处点来": {func(t *testing.T, d *drawer) { d.skills.Show(skills.At{ID: 1003}); d.Advance(settle) }, func(d *drawer) bool { return d.chosen("对账") }},
		"加号":    {func(t *testing.T, d *drawer) { d.do(t, "教一件事") }, func(d *drawer) bool { _, ok := d.AccessByRole(ui.RoleTextField, "教一件事"); return ok }},
		"关窗口": {func(t *testing.T, d *drawer) {
			if !d.skills.Unsaved() {
				t.Error("没说有没存的")
			}
			d.skills.Leave(func() { left = true })
			d.Advance(settle)
		}, func(*drawer) bool { return left }},
	} {
		t.Run(name, func(t *testing.T) {
			left = false
			d := skillsIn(t, prefsSetup{still: true})
			lib := d.world.Services().Skills
			title := func() string { x, _ := lib.Text(1001); return x.Title }
			d.pick(t, "周报")
			d.do(t, "编辑")
			d.write(t, "名字", "月报")
			away.go_(t, d)
			if !d.asked() || !d.HasText("要存下对「周报」的改动吗？") || away.gone(d) {
				t.Fatalf("没问就走了：%q", d.Texts())
			}
			d.Key(0, ui.KeyEscape) // 只是不走了
			d.Advance(settle)
			if d.asked() || d.field(t, "名字") != "月报" || away.gone(d) || !d.chosen("周报") || title() != "周报" {
				t.Fatalf("取消以后：还问着 %v，名字 %s，走了 %v，停在周报 %v，存着 %s", d.asked(), d.field(t, "名字"), away.gone(d), d.chosen("周报"), title())
			}
			away.go_(t, d)
			d.do(t, "不存")
			if d.asked() || !away.gone(d) || title() != "周报" || d.skills.Unsaved() {
				t.Fatalf("不存以后是 %q", d.Texts())
			}

			d.skills.Show(skills.At{ID: 1001})
			d.Advance(settle)
			left = false
			d.do(t, "编辑")
			d.write(t, "名字", "月报")
			away.go_(t, d)
			all := d.AccessAll() // 页上也有一颗「存储」，点小窗口里的
			for i := len(all) - 1; i >= 0; i-- {
				if all[i].Role == ui.RoleButton && all[i].Name == "存储" {
					d.ClickAt(center(all[i].Bounds))
					break
				}
			}
			d.Advance(settle)
			if d.asked() || !away.gone(d) || title() != "月报" {
				t.Errorf("存了以后标题是 %s，窗口里是 %q", title(), d.Texts())
			}
		})
	}
	// 没改过的，不问。
	d := skillsIn(t, prefsSetup{still: true})
	d.pick(t, "周报")
	d.do(t, "编辑")
	d.pick(t, "对账")
	if d.asked() || !d.row(t, "对账").Selected || d.editing() {
		t.Errorf("没改过也问：%q", d.Texts())
	}
}

// 改着的时候它在别处也被改过了，不悄悄盖掉：说清楚，字还在。看过新的以后接着写，再存就算数。
func TestAnEditNeverOverwritesAnotherOne(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	lib := d.world.Services().Skills
	d.pick(t, "周报")
	d.do(t, "编辑")
	d.write(t, "名字", "月报")
	other, _ := lib.Text(1001)
	other.Body = "鲸鱼改过的"
	if err := lib.Update(1001, other); err != nil {
		t.Fatal(err)
	}
	d.do(t, "存储")
	if now, _ := lib.Text(1001); now.Title != "周报" || now.Body != "鲸鱼改过的" {
		t.Fatalf("盖掉了：%+v", now)
	}
	if !d.HasText("没存下来") || d.field(t, "名字") != "月报" {
		t.Errorf("没说，或者字没了：%q", d.Texts())
	}
	d.do(t, "取消", "接着写", "存储")
	if now, _ := lib.Text(1001); now.Title != "月报" {
		t.Errorf("看过以后还是存不了：%+v", now)
	}
}

// 加号打开的是一页，一个框，不是小窗口，也没有滚动条。写一句，回车，话进了小鲸的对话，人也跟着去。
// 它写成草稿，点头以前谁也没有它。
func TestTeachingSomethingIsOneBox(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		apptest.In(t, lang)
		d := skillsIn(t, prefsSetup{still: true, lang: lang})
		d.do(t, locales.SkillsTeach())
		d.mac(true)
		if d.asked() {
			t.Fatalf("%s：弹出了小窗口：%q", lang, d.Texts())
		}
		boxes := 0
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleTextField && a.Name != locales.SkillsSearch() {
				boxes++
			}
			if a.Role == ui.RoleScroll && a.Name == locales.SkillsTeach() {
				a.Bounds.W -= theme.XS // 它贴着窗口的边，往里让一点才量得到底色
				if n := d.bar(a); n > 0 {
					t.Errorf("%s：有一条 %d 像素的滚动条", lang, n)
				}
			}
		}
		if boxes != 1 {
			t.Errorf("%s：有 %d 个框：%q", lang, boxes, d.Texts())
		}
	}
	apptest.In(t, "zh-Hans")
	d := skillsIn(t, prefsSetup{still: true})
	sv := d.world.Services()
	had := len(sv.Skills.Skills())
	var at skills.Place
	d.skills.Talk = func(p skills.Place) { at = p }
	d.pick(t, "周报")
	d.do(t, "教一件事")
	if a, _ := d.AccessByRole(ui.RoleButton, "交给小鲸"); !a.Disabled {
		t.Error("什么都没写就能交")
	}
	if got := d.holds(); got != "教一件事" {
		t.Errorf("光标在 %q", got)
	}
	d.Type("周报先写结论")
	d.Key(ui.Shift, ui.KeyEnter)
	d.Type("不超过一页")
	d.Key(0, ui.KeyEscape) // 先回去看一眼，字还在
	d.Advance(settle)
	if !d.row(t, "周报").Selected {
		t.Errorf("Esc 没回到周报：%q", d.Texts())
	}
	d.do(t, "教一件事")
	if got := d.field(t, "教一件事"); got != "周报先写结论\n不超过一页" {
		t.Errorf("回来以后框里是 %q", got)
	}
	d.Key(0, ui.KeyEnter)
	d.Advance(settle)
	es := sv.Conversations.Entries(fake.Main, 0, 1)
	if len(es) != 1 || es[0].Text != "周报先写结论\n不超过一页" || at.Whale != fake.Main || at.From != es[0].ID {
		t.Fatalf("对话里是 %+v，去的是 %+v", es, at)
	}
	if !d.row(t, "周报").Selected {
		t.Errorf("交出去以后没停回周报：%q", d.Texts())
	}
	d.step(80)
	if len(sv.Skills.Skills()) != had {
		t.Error("还没点头就有了")
	}
	d.do(t, "教一件事")
	if got := d.field(t, "教一件事"); got != "" {
		t.Errorf("交出去了框里还有 %q", got)
	}
}

// 一个技能都没有时，右边就是那个框，上面说清它是什么。再点加号还是它，光标在里面。
func TestAnEmptySkillsWindowIsTheBox(t *testing.T) {
	w := fake.New(func() time.Time { return noon }, 0)
	w.Bare()
	d := skillsIn(t, prefsSetup{still: true, world: w})
	d.skills.Talk = func(skills.Place) {}
	if !d.HasText("教一遍就够") || d.holds() != "教一件事" {
		t.Fatalf("空着的窗口是 %q，光标在 %q", d.Texts(), d.holds())
	}
	d.do(t, "教一件事")
	if n := len(slices.DeleteFunc(d.AccessAll(), func(a ui.AccessInfo) bool { return a.Role != ui.RoleTextField })); n != 1 || d.holds() != "教一件事" {
		t.Errorf("点了加号有 %d 个框，光标在 %q", n, d.holds())
	}
	d.Type("周报先写结论")
	d.do(t, "交给小鲸")
	d.step(80)
	d.Advance(settle)
	if !d.row(t, "刚才这套做法").Selected || !d.HasText("小鲸写好了，等你收下") {
		t.Errorf("写好了以后是 %q", d.Texts())
	}
}

// 换语言时画面整个重画，写到一半的字还在。
func TestAnEditStaysAsTheLanguageChanges(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	d.pick(t, "周报")
	d.do(t, "编辑")
	d.write(t, "名字", "月报")
	d.SetLocale("en")
	d.Advance(settle)
	if got := d.field(t, "Name"); got != "月报" {
		t.Errorf("换了语言，名字那一格是「%s」", got)
	}
}

// TestTourSkills 把技能窗口的每种样子都拍一张，给人看，不比对。
func TestTourSkills(t *testing.T) {
	if shots() == "" {
		t.Skip("要看图才跑")
	}
	for _, dark := range []bool{false, true} {
		tag := map[bool]string{false: "-light", true: "-dark"}[dark]
		skillsIn(t, prefsSetup{dark: dark}).shoot(t, "skills"+tag)
		d := skillsIn(t, prefsSetup{dark: dark})
		d.pick(t, "发布前检查")
		d.shoot(t, "skill"+tag)
		d.SetSystemMenus(false)
		d.do(t, "谁能用，"+d.who(t))
		d.shoot(t, "skill-who"+tag)
		d = skillsIn(t, prefsSetup{dark: dark})
		d.pick(t, "周报")
		d.shoot(t, "skill-page"+tag)
		d.do(t, "编辑")
		d.shoot(t, "skill-edit"+tag)
		d.write(t, "名字", "周报和月报")
		d.pick(t, "对账")
		d.shoot(t, "skill-leave"+tag)
		d.do(t, "取消")
		d.Key(0, ui.KeyEscape)
		d.Advance(settle)
		d.shoot(t, "skill-unsaved"+tag)
		d = skillsIn(t, prefsSetup{dark: dark})
		d.do(t, "教一件事")
		d.shoot(t, "skill-teach"+tag)
		d.Key(0, ui.KeyEscape)
		d.Key(ui.Cmd, ui.KeyF)
		d.Type("报销")
		d.Advance(settle)
		d.shoot(t, "skills-none"+tag)
		w := fake.New(func() time.Time { return noon }, 0)
		w.Bare()
		skillsIn(t, prefsSetup{dark: dark, world: w}).shoot(t, "skills-empty"+tag)
		skillsIn(t, prefsSetup{dark: dark, text: ui.NewSignal[float32](20)}).shoot(t, "skills-largest"+tag)
	}
}
