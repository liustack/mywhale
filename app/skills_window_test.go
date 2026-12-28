package app_test

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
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
	d.skills = app.NewSkillsWindow(o.world.Services(), o.text, func() []string { return o.picks })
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
	if got := chosen(); !strings.HasPrefix(got, "对账") || !d.HasText("核对账单和流水时用") || !d.HasText("怎么做") {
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
	v := app.NewSkillsWindow(world.Services(), ui.NewSignal[float32](theme.SizeBody), nil)
	v.Show(skills.At{ID: 1002})
	fresh := &drawer{desk: desk{world: world}, skills: v}
	fresh.mount(t, prefsSetup{}, v.View, theme.LibraryWidth, theme.LibraryHeight)
	if !fresh.row(t, "发布前检查").Selected {
		t.Error("没开过的窗口没停在发布前检查")
	}
	v.Show(skills.At{New: true})
	fresh.Advance(settle)
	if !fresh.HasText("新建技能") {
		t.Errorf("没弹出表单：%q", fresh.Texts())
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

// 短名收在「更多」里。因为它没存成的时候自己打开，看得见才改得了。
func TestAWrongShortNameShowsItself(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true, h: 900})
	d.do(t, "新建技能…")
	d.write(t, "名字", "又一份周报")
	d.write(t, "什么时候用", "周五")
	d.write(t, "怎么做", "照旧")
	d.do(t, "更多")
	d.write(t, "短名", "weekly-report")
	d.do(t, "更多")
	if _, ok := d.AccessByRole(ui.RoleTextField, "短名"); ok {
		t.Error("收起来了还看得见短名")
	}
	d.do(t, "创建")
	if _, ok := d.AccessByRole(ui.RoleTextField, "短名"); !ok || !d.HasText("已经有一个技能用这个短名了") {
		t.Error("短名重了，没说，或者看不到那一格")
	}
}

// 写到一半走开不拦着，能回来接着写。什么都没改就什么都不说。
func TestUnsavedSkillCanBePickedUpAgain(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	d.pick(t, "周报")
	d.do(t, "编辑…", "取消")
	if d.HasText("接着写") {
		t.Error("什么都没改，也说没存")
	}
	d.do(t, "编辑…")
	d.write(t, "名字", "月报")
	d.Key(0, ui.KeyEscape)
	d.Advance(settle)
	if d.HasText("月报") {
		t.Error("没存，列表里已经变了")
	}
	d.do(t, "接着写")
	if a, ok := d.AccessByRole(ui.RoleTextField, "名字"); !ok || a.Value != "月报" {
		t.Errorf("接着写，名字里是「%s」", a.Value)
	}
	d.do(t, "存储")
	if !d.HasText("月报") || d.HasText("接着写") {
		t.Error("存下以后，应当看得到新名字，不再说没存")
	}
}

func TestNewSkillWithFiles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "核对.sh")
	if err := os.WriteFile(file, []byte("make check\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := skillsIn(t, prefsSetup{still: true, h: 900, picks: []string{file}})
	d.do(t, "新建技能…")
	if a, _ := d.AccessByRole(ui.RoleButton, "创建"); !a.Disabled {
		t.Error("什么都没写就能创建")
	}
	d.write(t, "名字", "查链接")
	d.write(t, "什么时候用", "发文章之前")
	d.write(t, "怎么做", "逐个点开")
	d.do(t, "添加文件…")
	for deadline := time.Now().Add(5 * time.Second); !d.HasText("核对.sh") && time.Now().Before(deadline); {
		d.Frame()
	}
	d.do(t, "创建")
	lib := d.world.Services().Skills
	hits := lib.Search("查链接")
	if len(hits) != 1 {
		t.Fatalf("存下了 %d 个", len(hits))
	}
	text, err := lib.Text(hits[0].ID)
	if err != nil || len(text.Files) != 1 || string(text.Files[0].Content) != "make check\n" {
		t.Errorf("随带的文件是 %v，%v", text.Files, err)
	}
	for _, u := range lib.Uses(hits[0].ID) {
		if u.State == skills.Off || u.Own {
			t.Errorf("手写的技能应当所有鲸鱼都有，%d 那里是 %+v", u.Whale, u)
		}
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
		d.do(t, "编辑…")
		d.shoot(t, "skill-edit"+tag)
		d.write(t, "名字", "周报和月报")
		d.do(t, "取消")
		d.shoot(t, "skill-unsaved"+tag)
		d = skillsIn(t, prefsSetup{dark: dark})
		d.do(t, "新建技能…")
		d.shoot(t, "skill-new"+tag)
		d.do(t, "取消")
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
