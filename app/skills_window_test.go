package app_test

import (
	"cmp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/skills"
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

// left 是左边那一列从上到下的行。
func (d *drawer) left() (out []string) {
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleListItem && a.Bounds.X < theme.LibrarySide {
			out = append(out, a.Name)
		}
	}
	return out
}

func (d *drawer) chosen() string {
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleListItem && a.Selected {
			return a.Name
		}
	}
	return ""
}

// 左边是这台电脑上装着的。搜的时候只有搜到的。
func TestTheSkillsWindowListsWhatIsInstalled(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true, h: 1100})
	want := []string{
		"chart-kit，画折线图、柱状图时用，没生效", "meeting-notes，把录音稿或速记整理成会议纪要时用", "old-slides，没生效", "pdf-forms，填 PDF 表单、合并或者拆开 PDF 时用", "review-writing，逐句挑一篇稿子的毛病",
	}
	if got := d.left(); !slices.Equal(got, want) {
		t.Errorf("左边是 %q", got)
	}
	if !strings.HasPrefix(d.chosen(), "chart-kit") {
		t.Errorf("一打开停在 %q", d.chosen())
	}
	d.Key(0, ui.KeyDown)
	d.Advance(settle)
	if !strings.HasPrefix(d.chosen(), "meeting-notes") || !d.HasText("人名照原稿，不猜。") {
		t.Errorf("往下一个，停在 %q：%q", d.chosen(), d.Texts())
	}
	d.Key(ui.Cmd, ui.KeyF)
	d.Type("核") // 写在正文里
	d.Advance(settle)
	if got := d.left(); !slices.Equal(got, []string{want[1]}) {
		t.Errorf("搜「核」，左边是 %q", got)
	}
	d.Type("报销")
	d.Advance(settle)
	if !d.HasText("没有提到「核报销」的技能") || !d.HasText("人名照原稿，不猜。") {
		t.Errorf("搜不到，窗口里是 %q", d.Texts())
	}
	d.tidy(t)
}

// 技能窗口只看不改：没有加号，没有编辑、存储、删掉，没有谁能用，没有开关。哪一种行都一样。
func TestTheSkillsWindowOnlyShows(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true, h: 1100})
	may := []string{"在访达中显示", "再试一次", "看原话", "随带的 9 个文件"}
	for _, name := range []string{"meeting-notes", "pdf-forms", "chart-kit", "old-slides", "review-writing"} {
		d.pick(t, name)
		for _, a := range d.AccessAll() {
			switch {
			case a.Role == ui.RoleSwitch, a.Role == ui.RoleTextField && a.Name != "搜索技能", a.Role == ui.RoleButton && !slices.Contains(may, a.Name):
				t.Errorf("「%s」那一页上有 %v「%s」", name, a.Role, a.Name)
			}
		}
	}
}

// 装着的一页：什么时候用、正文、带着哪些文件、放在哪，和一颗「在访达中显示」。正文照 Markdown 画。
func TestAnInstalledSkillIsShownWhole(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true, h: 1000})
	var shown []string
	d.skills.Reveal = func(path string) error { shown = append(shown, path); return nil }
	d.pick(t, "meeting-notes")
	for _, want := range []string{"把录音稿或速记整理成会议纪要时用", "写什么", "人名照原稿，不猜。", "随带的文件", "scripts/clean.py", "脚本", "2 KB", "模板.md", "~/.agents/skills/meeting-notes"} {
		if !d.HasText(want) {
			t.Errorf("页上没有「%s」：%q", want, d.Texts())
		}
	}
	if d.HasText("没生效") && !strings.Contains(strings.Join(d.left(), ""), "没生效") || d.HasText("## 写什么") {
		t.Errorf("好好的一个：%q", d.Texts())
	}
	d.do(t, "在访达中显示")
	if !slices.Equal(shown, []string{"~/.agents/skills/meeting-notes"}) {
		t.Errorf("在访达里显示了 %q", shown)
	}
	// 文件多的先收着。
	d.pick(t, "pdf-forms")
	if d.HasText("scripts/fill.py") {
		t.Error("九个文件一打开就摊着")
	}
	d.do(t, "随带的 9 个文件")
	if !d.HasText("scripts/fill.py") {
		t.Errorf("点开看不到文件：%q", d.Texts())
	}
}

// 没到鲸鱼手上的说得出为什么，点名才用的和没带上的链接也说一句。能再试的给一颗按钮，要去改文件的没有。
func TestAnInstalledSkillSaysWhatIsWrong(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true, h: 1000})
	has := func(want ...string) {
		t.Helper()
		for _, w := range want {
			if !d.HasText(w) {
				t.Errorf("没写「%s」：%q", w, d.Texts())
			}
		}
	}
	d.pick(t, "old-slides")
	has("没生效", "SKILL.md 开头那几行写得不对，鲸鱼用不了")
	if _, ok := d.AccessByRole(ui.RoleButton, "再试一次"); ok {
		t.Error("要改文件才好的也给了「再试一次」")
	}
	d.do(t, "看原话")
	has("SKILL.md does not begin with a head between two lines of ---")

	d.pick(t, "review-writing")
	has("你说 /review-writing 时才用", "有 1 个链接指到别处，没带上", "examples")

	d.pick(t, "chart-kit")
	has("在夜里的构建那里没生效", "没装上")
	d.do(t, "再试一次")
	d.after()
	if d.HasText("在夜里的构建那里没生效") || strings.Contains(d.row(t, "chart-kit").Name, "没生效") {
		t.Errorf("好了还写着没生效：%q", d.Texts())
	}

	d.world.Install(skills.Installed{Name: "chart-kit", When: "画图时用", Waiting: []int64{fake.Tokyo}})
	d.after()
	has("下次跟东京之行说话时生效")
	var all []int64
	for _, w := range d.world.Services().Whales.Whales() {
		all = append(all, w.ID)
	}
	d.world.Install(skills.Installed{Name: "chart-kit", When: "画图时用", Waiting: all})
	d.after()
	has("下次说话时生效")

	// 归档了的那头没拿到，这会儿不关你的事。
	sv := d.world.Services()
	if err := sv.Whales.Archive(fake.Accounts, false); err != nil {
		t.Fatal(err)
	}
	d.world.Install(skills.Installed{Name: "chart-kit", When: "画图时用", Waiting: []int64{fake.Accounts}})
	d.after()
	if d.HasText("下次说话时生效") {
		t.Errorf("只有归档了的在等，也说了：%q", d.Texts())
	}
	d.world.Install(skills.Installed{Name: "chart-kit", When: "画图时用", Why: "没装上", Missed: []int64{fake.Accounts}})
	d.after()
	if d.HasText("没装上") || strings.Contains(d.row(t, "chart-kit").Name, "没生效") {
		t.Errorf("只有归档了的没拿到，也说了：%q", d.Texts())
	}
}

// 窗口开着时别的工具装了一个、拿走一个，左边跟着变，停在哪不变。
func TestTheSkillsWindowFollowsTheFolder(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	d.pick(t, "pdf-forms")
	d.world.Install(skills.Installed{Name: "budget", When: "排预算时用", Body: "先问总数。"})
	d.after()
	if d.row(t, "budget").Name != "budget，排预算时用" || !strings.HasPrefix(d.chosen(), "pdf-forms") {
		t.Errorf("装了一个以后，左边是 %q，停在 %q", d.left(), d.chosen())
	}
	d.world.Install(skills.Installed{Name: "pdf-forms", When: "填表时用", Body: "换了一版。"})
	d.after()
	if !d.HasText("换了一版。") {
		t.Errorf("正文没跟着变：%q", d.Texts())
	}
	d.world.Uninstall("pdf-forms")
	d.after()
	if _, ok := d.starts("pdf-forms，"); ok || d.chosen() == "" {
		t.Errorf("拿走以后，左边是 %q，停在 %q", d.left(), d.chosen())
	}
}

// 那个文件夹读不出来，左边头一行就是它，说清楚，能再试。一个都没有时也说，不说成什么都没装。
func TestAFolderThatCannotBeReadSaysSo(t *testing.T) {
	for _, bare := range []bool{false, true} {
		w := fake.New(func() time.Time { return noon }, 0)
		if bare {
			w.Bare()
		}
		w.LoseSkills("permission denied")
		d := skillsIn(t, prefsSetup{still: true, world: w})
		if !strings.HasPrefix(d.chosen(), "~/.agents/skills") || !d.HasText("鲸鱼手上的还是原来那些。") || d.HasText("别人写好的本事，拿来就会") {
			t.Errorf("一个都没有 %v：停在 %q，%q", bare, d.chosen(), d.Texts())
		}
		d.do(t, "看原话")
		if !d.HasText("permission denied") {
			t.Error("看不到原话")
		}
		d.do(t, "再试一次")
		d.after()
		if d.HasText("这个文件夹读不出来") {
			t.Errorf("好了还说读不出来：%q", d.Texts())
		}
	}
}

// 一个都没装，说清放到哪就有。装上一个，窗口里就是它。
func TestAnEmptySkillsWindow(t *testing.T) {
	w := fake.New(func() time.Time { return noon }, 0)
	w.Bare()
	d := skillsIn(t, prefsSetup{still: true, world: w})
	if !d.HasText("别人写好的本事，拿来就会") || !d.HasText("把技能放进 ~/.agents/skills，下一句话起鲸鱼就会做。") {
		t.Fatalf("空着的窗口是 %q", d.Texts())
	}
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton || a.Role == ui.RoleTextField {
			t.Errorf("空着的窗口里有 %v「%s」", a.Role, a.Name)
		}
	}
	w.Install(skills.Installed{Name: "budget", When: "排预算时用", Body: "先问总数。"})
	d.after()
	if !strings.HasPrefix(d.chosen(), "budget") || !d.HasText("先问总数。") {
		t.Errorf("装上以后是 %q", d.Texts())
	}
}

// 从别处点一个技能进来，一次就停在它上面，窗口开没开过都一样，搜着别的也看得见它。
func TestSkillsWindowOpensAtTheOne(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	d.Key(ui.Cmd, ui.KeyF)
	d.Type("纪要")
	d.skills.Show(skills.At{ID: skills.InstalledID("pdf-forms")})
	d.Advance(settle)
	if !d.row(t, "pdf-forms").Selected || !d.HasText("填 PDF 表单、合并或者拆开 PDF 时用") {
		t.Errorf("没停在 pdf-forms：%q", d.Texts())
	}
	world := fake.New(func() time.Time { return noon }, 0)
	v := app.NewSkillsWindow(world.Services(), ui.NewSignal[float32](theme.SizeBody))
	v.Show(skills.At{ID: skills.InstalledID("review-writing")})
	fresh := &drawer{desk: desk{world: world}, skills: v}
	fresh.mount(t, prefsSetup{}, v.View, theme.LibraryWidth, theme.LibraryHeight)
	if !fresh.row(t, "review-writing").Selected {
		t.Error("没开过的窗口没停在 review-writing")
	}
}

// TestTourSkills 把技能窗口的每种样子都拍一张，给人看，不比对。
func TestTourSkills(t *testing.T) {
	if shots() == "" {
		t.Skip("要看图才跑")
	}
	for _, dark := range []bool{false, true} {
		tag := map[bool]string{false: "-light", true: "-dark"}[dark]
		for name, file := range map[string]string{
			"meeting-notes": "skill-installed", "pdf-forms": "skill-files", "chart-kit": "skill-missed", "old-slides": "skill-broken", "review-writing": "skill-by-name",
		} {
			d := skillsIn(t, prefsSetup{dark: dark})
			d.pick(t, name)
			if name == "pdf-forms" {
				d.do(t, "随带的 9 个文件")
			}
			d.shoot(t, file+tag)
		}
		d := skillsIn(t, prefsSetup{dark: dark})
		d.Key(ui.Cmd, ui.KeyF)
		d.Type("报销")
		d.Advance(settle)
		d.shoot(t, "skills-none"+tag)
		w := fake.New(func() time.Time { return noon }, 0)
		w.LoseSkills("open ~/.agents/skills: permission denied")
		skillsIn(t, prefsSetup{dark: dark, world: w}).shoot(t, "skills-unread"+tag)
		w = fake.New(func() time.Time { return noon }, 0)
		w.Bare()
		skillsIn(t, prefsSetup{dark: dark, world: w}).shoot(t, "skills-empty"+tag)
		w = fake.New(func() time.Time { return noon }, 0)
		w.Bare()
		skillsIn(t, prefsSetup{dark: dark, world: w, lang: "en"}).shoot(t, "skills-empty-en"+tag)
		big := skillsIn(t, prefsSetup{dark: dark, text: ui.NewSignal[float32](20)})
		big.pick(t, "meeting-notes")
		big.shoot(t, "skills-largest"+tag)
	}
}
