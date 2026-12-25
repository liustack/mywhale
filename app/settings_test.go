package app_test

import (
	"cmp"
	"image/color"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/spending"
	"github.com/liustack/mywhale/theme"
)

// drawer 是一个开着的设置窗口和它背后的假数据。
type drawer struct {
	desk
	v      *app.Settings
	skills *app.SkillsWindow
	plugs  *app.ConnectorsWindow
	wires  *wires
	visits []visit // 从设置里去了哪几处
	// 窗口这会儿多宽，左边在哪。字号一变两样都跟着变。
	wide, left float32
}

// visit 是去一头鲸鱼那里，停在哪件长活跟前。
type visit struct{ whale, task int64 }

// fitted 把窗口拉到它要的宽，真窗口是 cmd/mywhale 在拉。
func (d *drawer) fitted(h float32) {
	d.Resize(d.wide, h)
	d.Advance(settle)
}

type prefsSetup struct {
	dark  bool
	still bool
	pane  app.Pane
	text  *ui.Signal[float32]
	world *fake.World
	h     float32
	picks []string // 选文件和文件夹时选中的
	lang  string   // 空的是中文
}

// filled 补上没写的。
func (o prefsSetup) filled() prefsSetup {
	if o.world == nil {
		o.world = fake.New(func() time.Time { return noon }, 0)
	}
	if o.text == nil {
		o.text = ui.NewSignal[float32](theme.SizeBody)
	}
	return o
}

func prefs(t testing.TB, o prefsSetup) *drawer {
	t.Helper()
	o = o.filled()
	sv := o.world.Services()
	v := app.NewSettings(sv)
	v.Summon, v.Login, v.Text = ui.NewSignal(ui.KeyShortcut{Mods: ui.Alt, Key: ui.KeySpace}), ui.NewSignal(true), o.text
	v.Language, v.Languages = ui.NewSignal(""), apptest.Languages
	v.SetSummon, v.SetLogin, v.Recording = func(ui.KeyShortcut) error { return nil }, func(bool) error { return nil }, func(bool) {}
	v.PickFolders = func() []string { return o.picks }
	v.Go(o.pane)
	d := &drawer{desk: desk{world: o.world}, v: v, wide: theme.SettingsWide(o.text.Peek())}
	v.Visit = func(whale, task int64) { d.visits = append(d.visits, visit{whale, task}) }
	v.Fit = func(width, right float32) { d.left, d.wide = d.left+right-(width-d.wide), width }
	d.mount(t, o, v.View, d.wide, cmp.Or(o.h, theme.SettingsHeight))
	v.SetLanguage = func(tag string) { d.SetLocale(cmp.Or(tag, "zh-CN")) }
	return d
}

// mount 把一个窗口开起来，不真的显示。
func (d *drawer) mount(t testing.TB, o prefsSetup, view func(), w, h float32) {
	t.Helper()
	d.Tester = ui.NewTesterWith(view, w, h, ui.TesterOptions{Dark: o.dark, ReduceMotion: o.still, Now: noon})
	d.SetLocale(cmp.Or(o.lang, "zh-CN"))
	d.SetTitleBar(ui.TitleBar{Height: 52, Left: 78, Bottom: 34, ControlsLeft: 20})
	d.SetScale(2)
	d.Advance(time.Second)
	t.Cleanup(func() {
		for _, at := range d.DisposedMemos() {
			if strings.Contains(at, "mywhale") {
				t.Errorf("读了已经释放的数据：%s", at)
			}
		}
		d.Close()
	})
}

// TestTourSettings 把设置窗口的每一页、每种状态都拍一张，给人看，不比对。
func TestTourSettings(t *testing.T) {
	if os.Getenv("MYWHALE_SHOTS") == "" {
		t.Skip("要看图才跑")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Error(err)
		}
	}
	for _, dark := range []bool{false, true} {
		tag := map[bool]string{false: "-light", true: "-dark"}[dark]
		beat := 700 * time.Millisecond
		at := func(p app.Pane, h float32, change func(w *fake.World)) *drawer {
			w := fake.New(func() time.Time { return noon }, 0)
			if change != nil {
				change(w)
			}
			return prefs(t, prefsSetup{dark: dark, pane: p, world: w, h: h})
		}
		for _, p := range []app.Pane{app.PaneGeneral, app.PaneNotices, app.PaneSpending, app.PaneFolders} {
			at(p, 0, nil).shoot(t, string(p)+tag)
		}
		at(app.PaneNotices, 0, (*fake.World).SilenceNotices).shoot(t, "notices-blocked"+tag)
		for _, p := range []app.Pane{app.PaneSpending, app.PaneFolders} {
			at(p, 0, (*fake.World).Bare).shoot(t, string(p)+"-empty"+tag)
		}
		d := at(app.PaneSpending, 0, func(w *fake.World) {
			w.Spend(fake.Tokyo, "把 2019 到 2026 年写东京 walking tour 的游记全部读一遍，按区分组", 21_300_000, 1_250_000)
		})
		must(d.Focus("一个后台任务，万 token"))
		d.Key(ui.Cmd, ui.KeyA)
		d.Type("很多")
		d.Key(0, ui.KeyEnter)
		d.Advance(beat)
		d.shoot(t, "spending-over"+tag)
	}
}

// TestTourTidied 拍整理记录。
func TestTourTidied(t *testing.T) {
	if os.Getenv("MYWHALE_SHOTS") == "" {
		t.Skip("要看图才跑")
	}
	for _, dark := range []bool{false, true} {
		tag := map[bool]string{false: "-light", true: "-dark"}[dark]
		d := open(t, setup{dark: dark, history: 40})
		for _, g := range d.win.Commands() {
			for _, c := range g.Commands {
				if c.ID == "tidies" {
					c.Do()
				}
			}
		}
		d.Advance(time.Second)
		d.shoot(t, "tidied"+tag)
	}
}

// do 做几步，哪一步没做成就停。
func (d *drawer) do(t *testing.T, labels ...string) {
	t.Helper()
	for _, l := range labels {
		if err := d.Click(l); err != nil {
			t.Fatal(err)
		}
		d.Advance(settle)
	}
}

func (d *drawer) named(whale int64) string {
	for _, w := range d.world.Services().Whales.Whales() {
		if w.ID == whale {
			return w.Name
		}
	}
	return ""
}

// text 是写着 s 的那几个字在哪。
func (d *drawer) text(t *testing.T, s string) ui.Rect {
	t.Helper()
	a, ok := d.AccessByRole(ui.RoleText, s)
	if !ok {
		t.Fatalf("没写「%s」", s)
	}
	return a.Bounds
}

// write 把一格里的字换成 text。
func (d *drawer) write(t *testing.T, label, text string) {
	t.Helper()
	a, ok := d.AccessByRole(ui.RoleTextField, label)
	if !ok {
		t.Fatalf("没有「%s」那一格", label)
	}
	d.ClickAt(center(a.Bounds))
	d.Key(ui.Cmd, ui.KeyA)
	if d.Type(text); text == "" {
		d.Key(0, ui.KeyBackspace)
	}
	d.Frame()
}

// after 让假数据走到结果出来。
func (d *drawer) after() {
	d.step(60)
	d.Advance(settle)
}

func (d *drawer) switched(t *testing.T, name string) ui.AccessInfo {
	t.Helper()
	a, ok := d.AccessByRole(ui.RoleSwitch, name)
	if !ok {
		t.Fatalf("没有「%s」的开关", name)
	}
	return a
}

// 每一页都能用键盘走到，标题跟着换。
func TestSettingsByKeyboard(t *testing.T) {
	d := prefs(t, prefsSetup{still: true})
	var titles []string
	d.v.Title = func(s string) { titles = append(titles, s) }
	d.do(t, "通用")
	for range 3 {
		d.Key(0, ui.KeyDown)
		d.Advance(settle)
	}
	if got := strings.Join(titles, " "); got != "通知 花费 文件夹" {
		t.Errorf("往下走过的是：%s", got)
	}
}

// 换文字大小，设置窗口自己的字也变，窗口跟着变宽，一行放得下的一样多。
// 点的那一档留在鼠标底下，再点一下点的还是它。
func TestSettingsFollowTheTextSize(t *testing.T) {
	d := prefs(t, prefsSetup{still: true})
	high := func() float32 { return d.text(t, "文字大小").H }
	was := high()
	size := map[string]float32{"最大": 20, "小": 12, "特大": 17, "大": 15, "标准": 13}
	for _, name := range []string{"最大", "小", "特大", "大", "标准"} {
		a, ok := d.AccessByRole(ui.RoleRadio, name)
		if !ok {
			t.Fatalf("没有「%s」这一档", name)
		}
		at := d.left + center(a.Bounds).X
		d.do(t, name)
		d.fitted(theme.SettingsHeight)
		if want := theme.SettingsWidth * size[name] / 13; abs(d.wide-want) > 0.01 {
			t.Errorf("%s：窗口宽 %v，应当是 %v", name, d.wide, want)
		}
		if got := high() / was; abs(got-size[name]/13) > 0.05 {
			t.Errorf("%s：字高是原来的 %v 倍", name, got)
		}
		a, _ = d.AccessByRole(ui.RoleRadio, name)
		if now := d.left + center(a.Bounds).X; abs(now-at) > 1 {
			t.Errorf("%s：点完它从 %v 挪到了 %v", name, at, now)
		}
	}
	d.v.Go(app.PaneNotices)
	d.Advance(settle)
	left := d.left
	d.v.Text.Set(20)
	d.Advance(settle)
	if abs(d.left-left) > 0.01 {
		t.Errorf("在主窗口里换了字号，设置窗口的左边挪了 %v", d.left-left)
	}
}

// 字最大时每一页都没有字被挤没。
func TestLargestTextFitsEveryPane(t *testing.T) {
	for _, p := range []app.Pane{app.PaneGeneral, app.PaneNotices, app.PaneSpending, app.PaneFolders} {
		d := prefs(t, prefsSetup{still: true, pane: p, text: ui.NewSignal[float32](20), h: 2400})
		d.shoot(t, string(p)+"-largest")
		for _, a := range d.AccessAll() {
			if a.Role != ui.RoleText && a.Bounds.W > 0 && a.Bounds.X+a.UnclippedBounds.W > d.wide+0.5 {
				t.Errorf("%s：「%s」出了窗口右边，在 %v", p, a.Name, a.UnclippedBounds)
			}
		}
	}
}

// 键盘离开左边那一列，选中的那行变灰，不给整列画框。
func TestSidebarSaysWhereTheKeysAre(t *testing.T) {
	d := prefs(t, prefsSetup{still: true})
	at := func(x, y float32) color.RGBA { return d.Image().RGBAAt(int(x*2), int(y*2)) }
	row := d.text(t, "通用")
	chosen := func() color.RGBA { return at(theme.SettingsSide-theme.SidebarInset-4, row.Y+row.H/2) }
	gray := func(c color.RGBA) bool { return c.R == c.G && c.G == c.B }
	if gray(chosen()) {
		t.Errorf("键盘在这一列，选中的那行是灰的：%v", chosen())
	}
	d.Key(0, ui.KeyTab)
	d.Advance(settle)
	if side := at(4, 500); !gray(chosen()) || chosen() == side {
		t.Errorf("键盘走开了，选中的那行是 %v，左栏是 %v", chosen(), side)
	}
	d.Key(ui.Shift, ui.KeyTab)
	d.Advance(settle)
	side := at(4, 300)
	for y := float32(60); y < theme.SettingsHeight-4; y += 2 {
		for _, x := range []float32{2, theme.SidebarInset - 2, theme.SettingsSide - 3} {
			if got := at(x, y); got != side {
				t.Fatalf("键盘在左边那一列，(%v, %v) 画了 %v", x, y, got)
			}
		}
	}
	if gray(chosen()) {
		t.Error("Tab 回来，选中的那行还是灰的")
	}
}

// Tab 走一圈，每一站都有名字。
func TestTabWalksTheSettings(t *testing.T) {
	for _, p := range []app.Pane{app.PaneGeneral, app.PaneNotices, app.PaneSpending, app.PaneFolders} {
		d := prefs(t, prefsSetup{still: true, pane: p})
		d.UseScreenReader()
		stops := map[string]bool{}
		for range 40 {
			d.Key(0, ui.KeyTab)
			d.Advance(settle)
			a, ok := d.focused()
			if !ok || a.Name == "" {
				t.Fatalf("%s：有一站没有名字，在 %v", p, a.Bounds)
			}
			if a.Bounds.Y < theme.BarHeight && a.Bounds.H > theme.Tool {
				t.Errorf("%s：「%s」走到时藏在工具栏底下", p, a.Name)
			}
			stops[a.Name] = true
		}
		if len(stops) < 3 {
			t.Errorf("%s：只走得到 %v", p, stops)
		}
	}
}

// 拨开关，开关自己一个像素也不动：状态的字变长变短，底下多出一行，都不能挪它。
func TestSwitchesStayPutWhenFlipped(t *testing.T) {
	for _, c := range []struct {
		pane app.Pane
		open string
		name string
	}{
		{app.PaneNotices, "", "后台任务做完了"},
	} {
		d := prefs(t, prefsSetup{pane: c.pane, h: 1200})
		if c.open != "" {
			d.do(t, c.open)
		}
		at := d.switched(t, c.name)
		d.ClickAt(center(at.Bounds))
		for i := range 90 {
			d.step(1)
			if now := d.switched(t, c.name); !near(center(now.Bounds), center(at.Bounds)) {
				t.Errorf("%s：拨「%s」第 %d 帧，它从 %v 挪到 %v", c.pane, c.name, i, at.Bounds, now.Bounds)
				break
			}
		}
	}
}

// 上限按万填。填错不生效，说还按多少算，按 Esc 回到原来的数。
func TestLimitsTakeOnlyRealNumbers(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneSpending, h: 900})
	purse := d.world.Services().Spending
	limits := func() spending.Limits { l, _ := purse.Limits(); return l }
	was := limits()
	const field = "一个后台任务，万 token"
	for _, bad := range []string{"很多", "0", "-5", ""} {
		d.write(t, field, bad)
		d.Key(0, ui.KeyEnter)
		d.Advance(settle)
		if limits() != was || !d.HasText("要填一个大于 0 的数") {
			t.Errorf("填「%s」，上限成了 %+v", bad, limits())
		}
	}
	d.Key(0, ui.KeyEscape)
	d.Advance(settle)
	if d.HasText("要填一个大于 0 的数") {
		t.Error("按了 Esc，还说填得不对")
	}
	d.write(t, field, "1,250.5")
	d.Key(0, ui.KeyTab) // 离开那一格就生效
	d.Advance(settle)
	if want := (spending.Limits{Day: was.Day, Task: 12_505_000, Run: was.Run}); limits() != want {
		t.Errorf("上限成了 %+v，应当是 %+v", limits(), want)
	}
}

// 花费先说占上限的几成。花过了头进度条变红，写超了多少，估的说一声，旁边能去调高。
func TestSpendingSaysHowMuchOfTheLimit(t *testing.T) {
	w := fake.New(func() time.Time { return noon }, 0)
	w.Bare()
	d := prefs(t, prefsSetup{still: true, pane: app.PaneSpending, world: w})
	if !d.HasText("用了上限的 0%") || !d.HasText("0，上限 2000 万 token") || d.HasText("是估的") {
		t.Errorf("还没花的时候写着 %q", d.Texts())
	}
	bar := func() color.RGBA {
		a, ok := d.AccessByRole(ui.RoleProgress, "今天用了上限的几成")
		if !ok {
			t.Fatal("没有进度条")
		}
		return d.Image().RGBAAt(int(a.Bounds.X*2)+8, int(a.Bounds.Y*2)+4)
	}
	w.Spend(fake.Tokyo, "翻一页", 90_000, 0)
	w.Spend(fake.Tokyo, "读一半", 9_910_000, 0)
	d.Advance(settle)
	if !d.HasText("用了上限的 50%") || !d.HasText("不到 1%") || bar().B < bar().R {
		t.Errorf("花了一半，写着 %q，进度条是 %v", d.Texts(), bar())
	}
	w.Spend(fake.Tokyo, "读游记", 11_300_000, 1_250_000)
	d.Advance(settle)
	if !d.HasText("用了上限的 107%") || !d.HasText("超了 130 万 token") || !d.HasText("有几次没做完，花了多少是估的，往多里算。") || bar().B < bar().R {
		t.Errorf("花过了头，写着 %q，进度条是 %v", d.Texts(), bar())
	}
	d.do(t, "调高上限")
	if a, ok := d.focused(); !ok || a.Name != "所有鲸鱼，一天加起来，万 token" {
		t.Errorf("按了调高上限，光标在「%s」", a.Name)
	}
}

// 每一处写着是谁花的，点了去那件长活跟前。鲸鱼不在了的点不动。
func TestSpendingLeadsToWhereItWent(t *testing.T) {
	w := fake.New(func() time.Time { return noon }, 0)
	w.Spend(9999, "走了的那头做的", 9_000_000, 0)
	d := prefs(t, prefsSetup{still: true, pane: app.PaneSpending, world: w})
	if !d.HasText("东京之行，86 万 token") {
		t.Errorf("没写是谁花的：%q", d.Texts())
	}
	a, ok := d.starts("看 20 家酒店，挑出 3 家")
	if !ok {
		t.Fatal("那一处点不动")
	}
	d.ClickAt(center(a.Bounds))
	d.Advance(settle)
	if want := (visit{fake.Tokyo, fake.TaskSurvey}); !slices.Equal(d.visits, []visit{want}) {
		t.Errorf("去了 %v，应当是 %v", d.visits, want)
	}
	if _, ok := d.starts("走了的那头做的"); ok {
		t.Error("鲸鱼不在了，还能点")
	}
}

// 上限旁边写着够做什么，边填边变，照最近一周真做完的算。一件都没做完过就不写。
func TestLimitsSayWhatTheyAreGoodFor(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneSpending, h: 900}) // 做完的两件是 42 万和 18 万
	for _, want := range []string{"照最近一周，大约够做 70 个后台任务", "最近一周，一个后台任务平均用到上限的 6%"} {
		if !d.HasText(want) {
			t.Errorf("没写「%s」", want)
		}
	}
	for text, want := range map[string]string{"300": "照最近一周，大约够做 10 个后台任务", "20": "照最近一周，不够做完一个后台任务"} {
		d.write(t, "所有鲸鱼，一天加起来，万 token", text)
		if !d.HasText(want) {
			t.Errorf("填了 %s，没写「%s」", text, want)
		}
	}
	d.write(t, "一个后台任务，万 token", "20")
	if !d.HasText("照最近一周，多半会半路停下") {
		t.Error("比平常的一件还少，没说")
	}
	w := fake.New(func() time.Time { return noon }, 0)
	w.Bare()
	d = prefs(t, prefsSetup{still: true, pane: app.PaneSpending, h: 900, world: w})
	for _, text := range d.Texts() {
		if strings.Contains(text, "最近一周") {
			t.Errorf("没做完过后台任务，写着「%s」", text)
		}
	}
}

// 文件夹都经主鲸鱼交出去，它删不掉，不会跟着谁收回。拖进来也一样，收回能撤销。
func TestFoldersGoThroughTheMainWhale(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneFolders, picks: []string{"/Users/you/甲"}})
	cab := d.world.Services().Folders
	whales := func(path string) []int64 {
		for _, f := range cab.Folders() {
			if f.Path == path {
				return f.Whales
			}
		}
		return nil
	}
	d.do(t, "添加文件夹…")
	for deadline := time.Now().Add(5 * time.Second); whales("/Users/you/甲") == nil && time.Now().Before(deadline); {
		d.Frame()
	}
	at := ui.Point{X: 500, Y: 400}
	d.DragFiles(at)
	d.Advance(settle)
	if !d.HasText("放开就添加，每头鲸鱼都能改") {
		t.Error("拖到上面，没说每头鲸鱼都能改")
	}
	d.DropFiles(at, "/Users/you/乙")
	d.Advance(settle)
	for _, path := range []string{"/Users/you/甲", "/Users/you/乙"} {
		if got := whales(path); !slices.Equal(got, []int64{fake.Main}) {
			t.Errorf("%s 经 %v 交出去", path, got)
		}
	}
	const paper = "/Volumes/Archive/笔记"
	was := whales(paper)
	d.do(t, "移除 笔记")
	if whales(paper) != nil {
		t.Error("没移除")
	}
	d.do(t, "撤销")
	if got := whales(paper); !slices.Equal(got, was) {
		t.Errorf("撤销以后经 %v，原来是 %v", got, was)
	}
}

// 系统没让弹，左边那一列看得出来，页里有出口。
func TestBlockedNoticesShowInTheSidebar(t *testing.T) {
	d := prefs(t, prefsSetup{still: true})
	if _, ok := d.AccessNamed("通知，弹不出"); ok {
		t.Error("没被挡也说有问题")
	}
	d.world.SilenceNotices()
	d.Advance(settle)
	if _, ok := d.AccessNamed("通知，弹不出"); !ok {
		t.Error("系统没让弹，左边那一列看不出来")
	}
	d.do(t, "通知")
	if _, ok := d.AccessByRole(ui.RoleButton, "打开系统设置"); !ok {
		t.Error("没有去系统设置的出口")
	}
	d.do(t, "定时任务跑完了")
	if !d.world.Services().Notices.Muted("routine_done") {
		t.Error("关了一类，没静音")
	}
}

// 整理记录从菜单打开，撤销一次以后就没有那几处改动了。
func TestTidyingCanBeUndone(t *testing.T) {
	d := open(t, setup{history: 20, still: true})
	if !d.command(t, "tidies") {
		t.Fatal("菜单里没有整理记录")
	}
	d.Advance(settle)
	if !d.HasText("原来记的是：README 里的数字要准") {
		t.Fatal("看不到改了什么")
	}
	d.click(t, "撤销这一次")
	d.Advance(settle)
	if d.HasText("原来记的是：README 里的数字要准") {
		t.Error("撤销了还在")
	}
	d.Key(0, ui.KeyEscape)
	d.Advance(settle)
	if d.HasText("小鲸的整理记录") {
		t.Error("按 Esc 没关上")
	}
}

// 在设置里换语言当场就换，停在原来那一页，每种语言用它自己的话写。
func TestLanguageChangesAtOnce(t *testing.T) {
	d := prefs(t, prefsSetup{pane: app.PaneGeneral})
	var title string
	d.v.Title = func(s string) { title = s }
	pick := func(at, name string) {
		t.Helper()
		d.do(t, at)
		if err := d.ChooseMenuItem(name); err != nil {
			t.Fatal(err)
		}
		d.Advance(settle)
	}
	pick("语言，跟随系统", "English")
	if !d.HasText("Open at login") || !d.HasText("What Whales Can Use") || d.HasText("开机时打开") || title != "General" {
		t.Fatalf("没换成英文，标题 %q：%q", title, d.Texts())
	}
	pick("Language, English", "简体中文")
	if !d.HasText("开机时打开") || title != "通用" {
		t.Errorf("没换回中文，标题 %q：%q", title, d.Texts())
	}
}

// 上限那一格中文按万填，英文按百万填。页面开着换了语言，格子里的数要跟着换，
// 不然离开那一格时旧的数会按新单位存下去，上限一下大了一百倍。
func TestLimitFieldsFollowTheLanguage(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneSpending, h: 900})
	purse := d.world.Services().Spending
	was, _ := purse.Limits()
	for _, c := range []struct{ tag, field, holds string }{
		{"en", "One background task, in million tokens", "5"},
		{"zh-CN", "一个后台任务，万 token", "500"},
	} {
		d.SetLocale(c.tag)
		d.Advance(settle)
		a, ok := d.AccessByRole(ui.RoleTextField, c.field)
		if !ok || a.Value != c.holds {
			t.Fatalf("%s 的格子里是「%s」，应当是「%s」", c.tag, a.Value, c.holds)
		}
		if err := d.Focus(c.field); err != nil {
			t.Fatal(err)
		}
		d.Key(0, ui.KeyEnter)
		d.Advance(settle)
		if now, _ := purse.Limits(); now != was {
			t.Fatalf("%s 按了回车，上限成了 %+v，原来是 %+v", c.tag, now, was)
		}
	}
}
