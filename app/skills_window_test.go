package app_test

import (
	"cmp"
	"fmt"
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

// skillsIn 开着技能窗口，平常那么大。
func skillsIn(t testing.TB, o prefsSetup) *drawer {
	t.Helper()
	o = o.filled()
	d := &drawer{desk: desk{world: o.world}}
	d.skills = app.NewSkillsWindow(o.world.Services(), o.text)
	d.mount(t, o, d.skills.View, cmp.Or(o.w, theme.SkillsWidth), cmp.Or(o.h, theme.SkillsHeight))
	return d
}

// row 是名字以 name 开头的一行：技能窗口里是一颗按钮，连接器窗口左边那一列里是列表的一项。
func (d *drawer) row(t testing.TB, name string) ui.AccessInfo {
	t.Helper()
	for _, role := range []ui.AccessRole{ui.RoleListItem, ui.RoleButton} {
		for _, a := range d.AccessAll() {
			if a.Role == role && of(a.Name, name) {
				return a
			}
		}
	}
	t.Fatalf("没有「%s」那一行：%q", name, d.Texts())
	return ui.AccessInfo{}
}

// of 报告读屏念的 said 是不是 name 那一行：就是名字，或者名字后面跟着别的话，中文英文都算。
func of(said, name string) bool {
	return said == name || strings.HasPrefix(said, name+"，") || strings.HasPrefix(said, name+", ")
}

// pick 点一行：技能窗口里推进来它那一页，连接器窗口里右边换成它。
func (d *drawer) pick(t testing.TB, name string) {
	t.Helper()
	d.ClickAt(center(d.row(t, name).Bounds))
	d.Advance(settle)
}

// listed 是技能窗口里从上到下的行，读屏念的那样。
func (d *drawer) listed() (out []string) {
	var names []string
	for _, k := range d.world.Services().Skills.Installed() {
		names = append(names, k.Name)
	}
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && slices.ContainsFunc(names, func(n string) bool { return of(a.Name, n) }) {
			out = append(out, a.Name)
		}
	}
	return out
}

// heading 是推进来的那一页的标题，没有推进来就是空的。
func (d *drawer) heading() string {
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleHeading && a.Bounds.Y < theme.BarHeight && a.Name != "技能" {
			return a.Name
		}
	}
	return ""
}

// keys 是键盘这会儿在哪一样上。
func (d *drawer) keys() string {
	a, _ := d.focused()
	return a.Name
}

// 一列从上到下：没生效的一组在前，每行写着为什么，再是好好的。底下一行灰字说它们在哪。
// 光标一进来就在搜索框里，搜的时候只有搜到的。
func TestTheSkillsWindowListsWhatIsInstalled(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	want := []string{
		"chart-kit，没装上", "old-slides，SKILL.md 开头那几行写得不对，鲸鱼用不了",
		"meeting-notes，把录音稿或速记整理成会议纪要时用", "pdf-forms，填 PDF 表单、合并或者拆开 PDF 时用", "review-writing，逐句挑一篇稿子的毛病，你说 /review-writing 时才用",
	}
	if got := d.listed(); !slices.Equal(got, want) {
		t.Errorf("窗口里是 %q", got)
	}
	if !d.HasText("没生效") || !d.HasText("装在 ~/.agents/skills") {
		t.Errorf("没写哪一组没生效、它们在哪：%q", d.Texts())
	}
	if d.heading() != "" {
		t.Errorf("一打开就推进来了「%s」", d.heading())
	}
	d.Type("核") // 写在正文里
	d.Advance(settle)
	if got := d.listed(); !slices.Equal(got, []string{want[2]}) {
		t.Errorf("搜「核」，窗口里是 %q", got)
	}
	d.Type("报销")
	d.Advance(settle)
	if got := d.listed(); len(got) > 0 || !d.HasText("没有提到「核报销」的技能") {
		t.Errorf("搜不到，窗口里是 %q：%q", got, d.Texts())
	}
	d.tidy(t)
}

// 一行几个字高就多高：说明一行的、两行的各是一样高，长到两行以上的截掉，不留一大块空。
func TestASkillRowIsAsHighAsItsWords(t *testing.T) {
	w := fake.New(func() time.Time { return noon }, 0)
	w.Install(skills.Installed{Name: "long-one", When: strings.Repeat("一句很长的说明，", 30), Body: "x"})
	d := skillsIn(t, prefsSetup{still: true, world: w})
	high := func(name string) float32 { return d.row(t, name).Bounds.H }
	one, long := high("meeting-notes"), high("long-one")
	if one != high("pdf-forms") || one > theme.RowTall+theme.XS {
		t.Errorf("说明一行的高 %v 和 %v", one, high("pdf-forms"))
	}
	if long <= one || long > one+2*theme.SizeNote {
		t.Errorf("说明很长的高 %v，一行的 %v", long, one)
	}
	if !d.HasText("一句很长的说明，一句很长的说明，") {
		t.Error("说明没写出来")
	}
}

// 点一行推进来它那一页：左上角返回，名字是标题，右上角在访达中显示。底下是什么时候用、正文、
// 随带的文件、它在哪。Esc 和 ⌘[ 退回去，键盘还在那一行上。
func TestASkillOpensOnItsOwnPage(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true, h: 1000})
	var shown []string
	d.skills.Reveal = func(path string) error { shown = append(shown, path); return nil }
	d.pick(t, "meeting-notes")
	if d.heading() != "meeting-notes" {
		t.Fatalf("推进来的是「%s」：%q", d.heading(), d.Texts())
	}
	for _, want := range []string{"把录音稿或速记整理成会议纪要时用", "写什么", "人名照原稿，不猜。", "随带的文件", "scripts/clean.py", "脚本", "2 KB", "模板.md", "~/.agents/skills/meeting-notes"} {
		if !d.HasText(want) {
			t.Errorf("页上没有「%s」：%q", want, d.Texts())
		}
	}
	if d.HasText("## 写什么") || d.HasText("没生效") || len(d.listed()) > 0 {
		t.Errorf("好好的一页上：%q，底下的行 %q", d.Texts(), d.listed())
	}
	back, ok := d.AccessByRole(ui.RoleButton, "返回")
	reveal, found := d.AccessByRole(ui.RoleButton, "在访达中显示")
	if !ok || !found || back.Bounds.Y > theme.BarHeight || reveal.Bounds.Y > theme.BarHeight || back.Bounds.X > reveal.Bounds.X {
		t.Fatalf("头上返回在 %v，在访达中显示在 %v", back.Bounds, reveal.Bounds)
	}
	d.ClickAt(center(reveal.Bounds))
	if !slices.Equal(shown, []string{"~/.agents/skills/meeting-notes"}) {
		t.Errorf("在访达里显示了 %q", shown)
	}
	for _, leave := range []func(){
		func() { d.Key(0, ui.KeyEscape) },
		func() { d.Key(ui.Cmd, ui.KeyBracketLeft) },
		func() { d.do(t, "返回") },
	} {
		leave()
		d.Advance(settle)
		if d.heading() != "" || len(d.listed()) != 5 {
			t.Errorf("没退回去：「%s」，%q", d.heading(), d.listed())
		}
		d.pick(t, "meeting-notes")
	}
	// 文件多的先收着。
	d.Key(0, ui.KeyEscape)
	d.Advance(settle)
	d.pick(t, "pdf-forms")
	if d.HasText("scripts/fill.py") {
		t.Error("九个文件一打开就摊着")
	}
	d.do(t, "随带的 9 个文件")
	if !d.HasText("scripts/fill.py") {
		t.Errorf("点开看不到文件：%q", d.Texts())
	}
}

// 上下键在行间走，回车打开，Esc 退回来键盘还在那一行，⌘F 回到搜索框。
func TestTheSkillsWindowWorksFromTheKeyboard(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	if !strings.Contains(d.keys(), "搜索技能") {
		t.Fatalf("一打开键盘在「%s」", d.keys())
	}
	d.Key(0, ui.KeyDown)
	d.Key(0, ui.KeyDown)
	d.Advance(settle)
	if !strings.HasPrefix(d.keys(), "old-slides") {
		t.Errorf("往下两步在「%s」", d.keys())
	}
	d.Key(0, ui.KeyDown)
	d.Key(0, ui.KeyDown)
	d.Key(0, ui.KeyUp)
	d.Advance(settle)
	if !strings.HasPrefix(d.keys(), "meeting-notes") {
		t.Errorf("跨过一组再退一步，在「%s」", d.keys())
	}
	d.Key(0, ui.KeyEnter)
	d.Advance(settle)
	if d.heading() != "meeting-notes" {
		t.Fatalf("回车打开的是「%s」", d.heading())
	}
	d.Key(0, ui.KeyEscape)
	d.Advance(settle)
	if d.heading() != "" || !strings.HasPrefix(d.keys(), "meeting-notes") {
		t.Errorf("退回来是「%s」，键盘在「%s」", d.heading(), d.keys())
	}
	d.Key(ui.Cmd, ui.KeyF)
	d.Type("纪要")
	d.Advance(settle)
	if got := d.listed(); len(got) != 1 || !strings.HasPrefix(got[0], "meeting-notes") {
		t.Errorf("⌘F 以后打字，窗口里是 %q", got)
	}
	d.Key(0, ui.KeyDown)
	d.Key(0, ui.KeyEnter)
	d.Advance(settle)
	d.Key(ui.Cmd, ui.KeyF)
	d.Advance(settle)
	if d.heading() != "" || !strings.Contains(d.keys(), "搜索技能") {
		t.Errorf("在一页上按 ⌘F：「%s」，键盘在「%s」", d.heading(), d.keys())
	}
}

// 技能窗口只看不改：没有编辑、存储、删掉，没有谁能用，没有开关。哪一页都一样。
func TestTheSkillsWindowOnlyShows(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true, h: 1000})
	may := []string{"在访达中显示", "再试一次", "看原话", "随带的 9 个文件", "返回"}
	check := func(where string) {
		t.Helper()
		for _, a := range d.AccessAll() {
			switch {
			case a.Role == ui.RoleSwitch, a.Role == ui.RoleTextField && a.Name != "搜索技能",
				a.Role == ui.RoleButton && !slices.Contains(may, a.Name) && !slices.Contains(d.listed(), a.Name):
				t.Errorf("%s上有 %v「%s」", where, a.Role, a.Name)
			}
		}
	}
	check("那一列")
	for _, name := range []string{"meeting-notes", "pdf-forms", "chart-kit", "old-slides", "review-writing"} {
		d.pick(t, name)
		check("「" + name + "」那一页")
		d.do(t, "返回")
	}
}

// 没生效的那一组，有能再试的，标题右边就有一颗「再试一次」，都要去改文件的没有。试好了它回到好好的那一组。
func TestASkillThatIsNotInForceCanBeTriedAgainInTheList(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	tries := 0
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "再试一次" {
			tries++
			if title, _ := d.AccessByRole(ui.RoleHeading, "没生效"); a.Bounds.Y > title.Bounds.Y+title.Bounds.H || a.Bounds.Y+a.Bounds.H < title.Bounds.Y {
				t.Errorf("「再试一次」在 %v，不在那一组的标题 %v 上", a.Bounds, title.Bounds)
			}
		}
	}
	if tries != 1 {
		t.Errorf("有 %d 颗「再试一次」", tries)
	}
	d.do(t, "再试一次")
	d.after()
	if got := d.listed(); !slices.Contains(got, "chart-kit，画折线图、柱状图时用") || d.heading() != "" {
		t.Errorf("好了以后窗口里是 %q，推进来「%s」", got, d.heading())
	}
	if _, ok := d.AccessByRole(ui.RoleButton, "再试一次"); ok {
		t.Error("只剩要改文件的，还有「再试一次」")
	}
}

// 那一页说得出为什么没生效，点名才用的和没带上的链接也说一句。能再试的给一颗按钮，要去改文件的没有。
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
	has("SKILL.md 开头那几行写得不对，鲸鱼用不了")
	if _, ok := d.AccessByRole(ui.RoleButton, "再试一次"); ok {
		t.Error("要改文件才好的也给了「再试一次」")
	}
	d.do(t, "看原话")
	has("SKILL.md does not begin with a head between two lines of ---")
	d.do(t, "返回")

	d.pick(t, "review-writing")
	has("你说 /review-writing 时才用", "有 1 个链接指到别处，没带上", "examples")
	d.do(t, "返回")

	d.pick(t, "chart-kit")
	has("在夜里的构建那里没生效", "没装上")
	d.do(t, "再试一次")
	d.after()
	if d.HasText("在夜里的构建那里没生效") || d.heading() != "chart-kit" {
		t.Errorf("好了还写着没生效，或者退出去了：「%s」%q", d.heading(), d.Texts())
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
	if d.HasText("没装上") {
		t.Errorf("只有归档了的没拿到，也说了：%q", d.Texts())
	}
	d.do(t, "返回")
	if got := d.listed(); !slices.Contains(got, "chart-kit，画图时用") {
		t.Errorf("只有归档了的没拿到，列在没生效里：%q", got)
	}
}

// 窗口开着时别的工具装了一个、拿走一个，跟着变。开着的那一页没了就退回去。
func TestTheSkillsWindowFollowsTheFolder(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	d.world.Install(skills.Installed{Name: "budget", When: "排预算时用", Body: "先问总数。"})
	d.after()
	if got := d.listed(); !slices.Contains(got, "budget，排预算时用") {
		t.Errorf("装了一个以后是 %q", got)
	}
	d.pick(t, "pdf-forms")
	d.world.Install(skills.Installed{Name: "pdf-forms", When: "填表时用", Body: "换了一版。"})
	d.after()
	if !d.HasText("换了一版。") || d.heading() != "pdf-forms" {
		t.Errorf("正文没跟着变：%q", d.Texts())
	}
	d.world.Uninstall("pdf-forms")
	d.after()
	if got := d.listed(); d.heading() != "" || slices.ContainsFunc(got, func(n string) bool { return strings.HasPrefix(n, "pdf-forms") }) {
		t.Errorf("拿走以后推进来「%s」，窗口里是 %q", d.heading(), got)
	}
}

// 那个文件夹读不出来，头一行就说，能再试。一个都没有时也说，不说成什么都没装。
func TestAFolderThatCannotBeReadSaysSo(t *testing.T) {
	for _, bare := range []bool{false, true} {
		w := fake.New(func() time.Time { return noon }, 0)
		if bare {
			w.Bare()
		}
		w.LoseSkills("permission denied")
		d := skillsIn(t, prefsSetup{still: true, world: w})
		first, ok := d.AccessByRole(ui.RoleText, "这个文件夹读不出来")
		if !ok || !d.HasText("鲸鱼手上的还是原来那些。") || d.HasText("把技能放进 ~/.agents/skills，下一句话起鲸鱼就会做。") {
			t.Errorf("一个都没有 %v：%q", bare, d.Texts())
		}
		if rows := d.listed(); !bare && (len(rows) != 5 || d.row(t, "chart-kit").Bounds.Y < first.Bounds.Y) {
			t.Errorf("读不出来时，装着的是 %q，那一句在 %v", rows, first.Bounds)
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

// 一个都没装，正中一句话说放到哪就有，和一颗在访达中显示。装上一个，窗口里就是它。
func TestAnEmptySkillsWindow(t *testing.T) {
	w := fake.New(func() time.Time { return noon }, 0)
	w.Bare()
	d := skillsIn(t, prefsSetup{still: true, world: w})
	var shown []string
	d.skills.Reveal = func(path string) error { shown = append(shown, path); return nil }
	if !d.HasText("把技能放进 ~/.agents/skills，下一句话起鲸鱼就会做。") {
		t.Fatalf("空着的窗口是 %q", d.Texts())
	}
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleTextField || a.Role == ui.RoleButton && a.Name != "在访达中显示" {
			t.Errorf("空着的窗口里有 %v「%s」", a.Role, a.Name)
		}
	}
	d.do(t, "在访达中显示")
	if !slices.Equal(shown, []string{"~/.agents/skills"}) {
		t.Errorf("在访达里显示了 %q", shown)
	}
	w.Install(skills.Installed{Name: "budget", When: "排预算时用", Body: "先问总数。"})
	d.after()
	if got := d.listed(); !slices.Equal(got, []string{"budget，排预算时用"}) || d.HasText("把技能放进 ~/.agents/skills，下一句话起鲸鱼就会做。") {
		t.Errorf("装上以后是 %q：%q", got, d.Texts())
	}
}

// 从别处点一个技能进来，直接是它那一页，返回是那一列。窗口开没开过、搜着别的都一样。
func TestSkillsWindowOpensAtTheOne(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	d.Type("纪要")
	d.skills.Show(skills.At{ID: skills.InstalledID("pdf-forms")})
	d.Advance(settle)
	if d.heading() != "pdf-forms" || !d.HasText("填 PDF 表单、合并或者拆开 PDF 时用") {
		t.Errorf("没打开 pdf-forms：「%s」%q", d.heading(), d.Texts())
	}
	d.do(t, "返回")
	if len(d.listed()) != 5 {
		t.Errorf("返回以后是 %q", d.listed())
	}
	world := fake.New(func() time.Time { return noon }, 0)
	v := app.NewSkillsWindow(world.Services(), ui.NewSignal[float32](theme.SizeBody))
	v.Show(skills.At{ID: skills.InstalledID("review-writing")})
	fresh := &drawer{desk: desk{world: world}, skills: v}
	fresh.mount(t, prefsSetup{still: true}, v.View, theme.SkillsWidth, theme.SkillsHeight)
	if fresh.heading() != "review-writing" {
		t.Errorf("没开过的窗口打开的是「%s」", fresh.heading())
	}
	fresh.do(t, "返回")
	if len(fresh.listed()) != 5 {
		t.Errorf("返回以后是 %q", fresh.listed())
	}
}

// 那一列居中，窗口拉宽了也不跟着变宽。最窄的窗口里照样放得下。
func TestTheSkillsColumnStaysInTheMiddle(t *testing.T) {
	for _, wide := range []float32{theme.SkillsLeast, theme.SkillsWidth, 1000} {
		d := skillsIn(t, prefsSetup{still: true, w: wide})
		row := d.row(t, "meeting-notes").Bounds
		left, right := row.X, wide-row.X-row.W
		if left < theme.LG || left-right > 1 || right-left > 1 || row.W > theme.SkillsColumn {
			t.Errorf("窗口宽 %v，那一行从 %v 到 %v", wide, row.X, row.X+row.W)
		}
	}
}

// TestTourSkills 把技能窗口的每种样子都拍一张，给人看，不比对。
func TestTourSkills(t *testing.T) {
	if shots() == "" {
		t.Skip("要看图才跑")
	}
	many := func(w *fake.World) {
		for i := range 24 {
			w.Install(skills.Installed{Name: fmt.Sprintf("skill-%02d", i+1), When: "整理一类文件时用，照上面写好的顺序一样一样来", Body: "x"})
		}
	}
	for _, lang := range []string{"", "en"} {
		for _, dark := range []bool{false, true} {
			tag := map[bool]string{false: "-light", true: "-dark"}[dark]
			if lang != "" {
				tag = "-" + lang + tag
			}
			at := func(file string, o prefsSetup, change func(w *fake.World), then func(d *drawer)) {
				w := worldIn(lang, 0)
				if change != nil {
					change(w)
				}
				o.world, o.dark, o.lang = w, dark, lang
				d := skillsIn(t, o)
				if then != nil {
					then(d)
				}
				d.shoot(t, file+tag)
			}
			at("list", prefsSetup{}, nil, nil)
			at("list-fine", prefsSetup{}, func(w *fake.World) {
				for _, k := range w.Services().Skills.Installed() {
					if k.Why != "" {
						k.Why, k.Detail, k.Fixable, k.Missed = "", "", false, nil
						w.Install(k)
					}
				}
			}, nil)
			at("list-empty", prefsSetup{}, (*fake.World).Bare, nil)
			at("list-unread", prefsSetup{}, func(w *fake.World) { w.LoseSkills("open ~/.agents/skills: permission denied") }, nil)
			at("list-unread-empty", prefsSetup{}, func(w *fake.World) { w.Bare(); w.LoseSkills("open ~/.agents/skills: permission denied") }, nil)
			at("list-found", prefsSetup{}, nil, func(d *drawer) { d.Type("PDF"); d.Advance(settle) })
			at("list-lost", prefsSetup{}, nil, func(d *drawer) { d.Type("报销"); d.Advance(settle) })
			at("list-many", prefsSetup{}, many, nil)
			at("list-many-scrolled", prefsSetup{}, many, func(d *drawer) { d.Scroll(center(d.row(t, "meeting-notes").Bounds), 0, 600); d.Advance(settle) })
			at("list-narrowest", prefsSetup{w: theme.SkillsLeast, h: theme.SkillsShort}, nil, nil)
			at("list-largest", prefsSetup{text: ui.NewSignal[float32](20)}, nil, nil)
			at("list-largest-narrowest", prefsSetup{text: ui.NewSignal[float32](20), w: theme.SkillsLeast, h: theme.SkillsShort}, nil, nil)
			for _, name := range []string{"meeting-notes", "pdf-forms", "chart-kit", "old-slides", "review-writing"} {
				at("page-"+name, prefsSetup{}, nil, func(d *drawer) {
					d.pick(t, name)
					if name == "pdf-forms" {
						d.do(t, locales.SkillsFilesMany(9))
					}
				})
			}
			at("page-largest", prefsSetup{text: ui.NewSignal[float32](20)}, nil, func(d *drawer) { d.pick(t, "meeting-notes") })
			at("page-narrowest", prefsSetup{w: theme.SkillsLeast, h: theme.SkillsShort}, nil, func(d *drawer) { d.pick(t, "chart-kit") })
			at("list-wide", prefsSetup{w: 1000}, nil, nil)
			at("page-wide", prefsSetup{w: 1000}, nil, func(d *drawer) { d.pick(t, "chart-kit") })
			at("page-chart-kit-original", prefsSetup{}, nil, func(d *drawer) { d.pick(t, "chart-kit"); d.do(t, locales.CommonSeeOriginal()) })
		}
	}
}

// 没生效的原因是应用自己说的话，跟着窗口的语言，列表里和推进来的一页上都是。
// 技能的说明和正文是写它的人写的，鲸鱼的名字是你起的，都照原样，假数据里是中文。
func TestTheSkillsWindowSaysWhyInItsLanguage(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true, world: worldIn("en", 0), lang: "en"})
	var theirs []string
	var bad []string
	for _, k := range d.world.Services().Skills.Installed() {
		theirs = append(theirs, k.When, strings.TrimSpace(k.Body))
		if k.Why != "" {
			bad = append(bad, k.Name)
		}
	}
	for _, w := range d.world.Services().Whales.Whales() {
		theirs = append(theirs, w.Name)
	}
	ours := func(where string) {
		t.Helper()
		for _, s := range d.Texts() {
			left := s
			for _, x := range theirs {
				if x != "" {
					left = strings.ReplaceAll(left, x, "")
				}
			}
			if han.MatchString(left) {
				t.Errorf("%s写着 %q", where, s)
			}
		}
	}
	if len(bad) == 0 {
		t.Fatal("假数据里没有没生效的")
	}
	ours("那一列里")
	for _, name := range bad {
		d.pick(t, name)
		ours(name + " 那一页上")
		d.Key(0, ui.KeyEscape)
		d.Advance(settle)
	}
}

// 点名才用是行尾的灰字，和底下那行说明一样大，不像一个标题。它和箭头一起在整行的正中，两行字的行也是。
func TestByNameOnlyIsQuietAtTheEndOfTheRow(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	tag, ok := d.Find(locales.SkillsByNameTag())
	under, _ := d.Find("逐句挑一篇稿子的毛病")
	if !ok || tag.H != under.H {
		t.Errorf("点名才用高 %v，底下那行说明高 %v", tag.H, under.H)
	}
	row := d.row(t, "review-writing").Bounds
	if mid := tag.Y + tag.H/2; mid-(row.Y+row.H/2) > 0.5 || (row.Y+row.H/2)-mid > 0.5 || tag.X+tag.W > row.X+row.W {
		t.Errorf("点名才用在 %+v，那一行在 %+v", tag, row)
	}
}

// 头上的东西跟着那一列走，不跟着窗口边：一页右上角的「在访达中显示」右边和那一列的右边对齐，
// 返回和标题从那一列的左边起，窗口窄到那一列挤着红绿灯了，才往右让开红绿灯。那一列上的标题也是。
func TestTheSkillsHeadFollowsTheColumn(t *testing.T) {
	for _, wide := range []float32{theme.SkillsLeast, theme.SkillsWidth, 1000} {
		d := skillsIn(t, prefsSetup{still: true, w: wide})
		column := min(theme.SkillsColumn, wide-2*theme.LG)
		left, right := (wide-column)/2, (wide+column)/2
		start := max(left, theme.SM+78) // 测试里的红绿灯让到 78
		near := func(a, b float32) bool { return a-b < 0.5 && b-a < 0.5 }
		var title ui.Rect
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleHeading && a.Name == locales.SettingsSkills() {
				title = a.Bounds
			}
		}
		if !near(title.X, start) {
			t.Errorf("窗口宽 %v，那一列上的标题从 %v 起，该从 %v", wide, title.X, start)
		}
		d.pick(t, "meeting-notes")
		var back, reveal ui.AccessInfo
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleButton && a.Bounds.Y < theme.BarHeight {
				switch a.Name {
				case locales.CommonBack():
					back = a
				case locales.FilesReveal():
					reveal = a
				}
			}
		}
		if !near(back.Bounds.X, start) || !near(reveal.Bounds.X+reveal.Bounds.W, right) {
			t.Errorf("窗口宽 %v，那一列从 %v 到 %v，返回从 %v 起，在访达中显示到 %v 止", wide, left, right, back.Bounds.X, reveal.Bounds.X+reveal.Bounds.W)
		}
	}
}

// 一页上没生效的那一个照系统设置里出了错的一项：一行写清为什么，「看原话」「再试一次」在同一行的右端，
// 不另起一个写着「没生效」的标题。只对几头鲸鱼没生效的，是哪几头写在原因底下一行灰字。
func TestWhatIsWrongWithASkillIsOneLineOnItsPage(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	mid := func(r ui.Rect) float32 { return r.Y + r.H/2 }
	near := func(a, b float32) bool { return a-b < 0.5 && b-a < 0.5 }
	d.pick(t, "old-slides")
	why, _ := d.Find("SKILL.md 开头那几行写得不对，鲸鱼用不了")
	raw, ok := d.Find("看原话")
	if slices.Contains(d.Texts(), "没生效") || !ok || !near(mid(why), mid(raw)) || raw.X < why.X+why.W {
		t.Errorf("原因在 %+v，看原话在 %+v：%q", why, raw, d.Texts())
	}
	d.do(t, "返回")

	d.pick(t, "chart-kit")
	why, _ = d.Find("没装上")
	who, _ := d.Find("在夜里的构建那里没生效")
	raw, _ = d.Find("看原话")
	again, ok := d.Find("再试一次")
	if slices.Contains(d.Texts(), "没生效") || !ok || !near(mid(raw), mid(again)) || who.Y < why.Y+why.H || !near(who.X, why.X) || again.X < raw.X {
		t.Errorf("原因在 %+v，哪一头在 %+v，看原话在 %+v，再试一次在 %+v：%q", why, who, raw, again, d.Texts())
	}
	if !near(mid(again), (why.Y+who.Y+who.H)/2) {
		t.Errorf("再试一次在 %+v，没在原因和底下那行的正中", again)
	}
}
