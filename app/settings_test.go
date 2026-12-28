package app_test

import (
	"cmp"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/app/updates"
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
	// 里面的东西要窗口多宽多高，要过几次。
	wide, high float32
	fits       int
}

// visit 是去一头鲸鱼那里，停在哪条支线跟前。
type visit struct{ whale, task int64 }

// fitted 把窗口拉到它要的大小，真窗口是 cmd/mywhale 在拉。
func (d *drawer) fitted() {
	d.Resize(d.wide, d.high)
	d.Advance(settle)
}

type prefsSetup struct {
	dark  bool
	still bool
	pane  app.Pane
	text  *ui.Signal[float32]
	world *fake.World
	// updates 是能自动更新的那种装法。
	updates bool
	w, h    float32              // 窗口多宽多高，空着是平常的
	picks   []string             // 选文件和文件夹时选中的
	at      *ui.Signal[app.Pane] // 停在哪一页记在哪，空的就只看 pane
	lang    string               // 空的是中文
	// finder 是访达右键菜单里那一项开着没有，没有那一项就是 nil。refuses 是系统不让拨。
	finder  *app.FinderMenu
	refuses bool
}

// filled 补上没写的。
func (o prefsSetup) filled() prefsSetup {
	if o.world == nil {
		o.world = worldIn(o.lang, 0)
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
	if o.at == nil {
		o.at = ui.NewSignal(o.pane)
	}
	v := app.NewSettings(sv, o.at)
	v.Summon, v.Login, v.Text = ui.NewSignal(ui.KeyShortcut{Mods: ui.Alt, Key: ui.KeySpace}), ui.NewSignal(true), o.text
	v.Language, v.Languages = ui.NewSignal(""), apptest.Languages
	if o.finder != nil {
		v.Finder = ui.NewSignal(*o.finder)
		v.SetFinder = func(on bool) app.FinderMenu {
			if o.refuses {
				return app.FinderMenu{On: !on, Stuck: true}
			}
			return app.FinderMenu{On: on}
		}
	}
	if o.updates {
		v.Updates = updates.New(&updater{}, updates.News{}, sv.Now)
	}
	v.SetSummon, v.SetLogin, v.Recording = func(ui.KeyShortcut) error { return nil }, func(bool) error { return nil }, func(bool) {}
	v.PickFolders = func() []string { return o.picks }
	d := &drawer{desk: desk{world: o.world}, v: v, wide: theme.SettingsWide(o.text.Peek())}
	v.Visit = func(whale, task int64) { d.visits = append(d.visits, visit{whale, task}) }
	v.Fit = func(width, height float32) { d.wide, d.high, d.fits = width, height, d.fits+1 }
	d.mount(t, o, v.View, d.wide, cmp.Or(o.h, 400))
	v.SetLanguage = func(tag string) { d.SetLocale(cmp.Or(tag, "zh-CN")) }
	if o.h == 0 {
		d.fitted()
	}
	return d
}

// mount 把一个窗口开起来，不真的显示。
func (d *drawer) mount(t testing.TB, o prefsSetup, view func(), w, h float32) {
	t.Helper()
	d.Tester = enter(view, w, h, o.lang, ui.TesterOptions{Dark: o.dark, ReduceMotion: o.still, Now: noon})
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
	for _, dark := range []bool{false, true} {
		tag := map[bool]string{false: "-light", true: "-dark"}[dark]
		at := func(o prefsSetup, change func(w *fake.World)) *drawer {
			o.dark, o.world = dark, fake.New(func() time.Time { return noon }, 0)
			if change != nil {
				change(o.world)
			}
			return prefs(t, o)
		}
		for _, p := range panes {
			at(prefsSetup{pane: p, updates: true}, nil).shoot(t, "settings-"+string(p)+tag)
			at(prefsSetup{pane: p, updates: true, lang: "en"}, nil).shoot(t, "settings-"+string(p)+"-en"+tag)
			at(prefsSetup{pane: p, updates: true, text: ui.NewSignal[float32](20)}, nil).shoot(t, "settings-"+string(p)+"-largest"+tag)
		}
		at(prefsSetup{pane: app.PaneGeneral}, (*fake.World).SilenceNotices).shoot(t, "settings-general-blocked"+tag)
		for _, lang := range []string{"zh-Hans", "en"} {
			at(prefsSetup{pane: app.PaneGeneral, updates: true, lang: lang, finder: &app.FinderMenu{On: true}}, nil).shoot(t, "settings-general-finder-"+lang+tag)
			at(prefsSetup{pane: app.PaneGeneral, updates: true, lang: lang, finder: &app.FinderMenu{Stuck: true}}, nil).shoot(t, "settings-general-finder-off-"+lang+tag)
		}
		for _, p := range []app.Pane{app.PaneSpending, app.PaneFolders} {
			at(prefsSetup{pane: p}, (*fake.World).Bare).shoot(t, "settings-"+string(p)+"-empty"+tag)
		}
		at(prefsSetup{pane: app.PaneFolders}, crowd).shoot(t, "settings-folders-many"+tag)
		at(prefsSetup{pane: app.PaneSpending}, func(w *fake.World) {
			w.Spend(fake.Tokyo, "把 2019 到 2026 年写东京 walking tour 的游记全部读一遍，按区分组", 21_300_000, 1_250_000)
		}).shoot(t, "settings-spending-over"+tag)
		d := at(prefsSetup{pane: app.PaneSpending}, nil)
		d.SetSystemMenus(false)
		d.do(t, "一天最多花，2000 万 token")
		d.shoot(t, "settings-spending-menu"+tag)
	}
}

// 访达右键菜单的开关说的是系统的话。系统没让拨，就不留一颗拨过去了的开关，写现在是什么样，给一颗去系统设置的按钮。
func TestTheFinderSwitchNeverClaimsWhatIsNotSo(t *testing.T) {
	const row, page = "访达右键菜单", "打开系统设置…"
	if d := prefs(t, prefsSetup{still: true}); d.HasText(row) {
		t.Error("没打包的应用没有这一项，不该有这一行")
	}

	d := prefs(t, prefsSetup{still: true, finder: &app.FinderMenu{}})
	if a := d.switched(t, row); a.Checked {
		t.Error("没开着，开关却开着")
	}
	d.do(t, row)
	if a := d.switched(t, row); !a.Checked || !d.HasText("选中文件点右键，就有「交给鲸鱼…」") {
		t.Errorf("打开以后，开关是 %v：%q", a.Checked, d.Texts())
	}

	for _, was := range []bool{false, true} {
		d := prefs(t, prefsSetup{still: true, refuses: true, finder: &app.FinderMenu{On: was}})
		opened := 0
		d.v.OpenFinder = func() error { opened++; return nil }
		d.do(t, row)
		says := map[bool]string{false: "没开。去系统设置里把 MyWhale 打开。", true: "还开着。去系统设置里把 MyWhale 关掉。"}[was]
		if _, ok := d.AccessByRole(ui.RoleSwitch, row); ok || !d.HasText(says) {
			t.Errorf("没拨成，应当写「%s」，没有开关（%v）：%q", says, ok, d.Texts())
		}
		if d.do(t, page); opened != 1 {
			t.Errorf("「%s」叫了 %d 次", page, opened)
		}
		d.v.Finder.Set(app.FinderMenu{On: !was}) // 在系统设置里拨好，回来了
		d.Advance(settle)
		if a := d.switched(t, row); a.Checked == was || d.HasText(says) {
			t.Errorf("拨好回来以后，开关是 %v：%q", a.Checked, d.Texts())
		}
	}
}

// panes 是设置里的几页，照标签的顺序。
var panes = []app.Pane{app.PaneGeneral, app.PaneFolders, app.PaneSpending}

// crowd 让鲸鱼能改的文件夹多到一页放不下。
func crowd(w *fake.World) {
	for i := range 12 {
		if err := w.Services().Folders.Add(fake.Main, fmt.Sprintf("/Users/you/Projects/%c", 'A'+i)); err != nil {
			panic(err)
		}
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

// choose 打开一个菜单，挑里面的一项。
func (d *drawer) choose(t *testing.T, menu, item string) {
	t.Helper()
	d.do(t, menu)
	if err := d.ChooseMenuItem(item); err != nil {
		t.Fatal(err)
	}
	d.Advance(settle)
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
	for range 2 {
		d.Key(0, ui.KeyRight)
		d.Advance(settle)
	}
	d.Key(0, ui.KeyLeft)
	d.Advance(settle)
	if got := strings.Join(titles, " "); got != "文件夹 花费 文件夹" {
		t.Errorf("走过的是：%s", got)
	}
}

// 一页有多高窗口就多高，换一次页只变一次，变完了不用再变。换完每一行都看得见，不用滚。
func TestTheWindowIsAsTallAsThePage(t *testing.T) {
	d := prefs(t, prefsSetup{still: true})
	names := map[app.Pane]string{app.PaneGeneral: "通用", app.PaneFolders: "文件夹", app.PaneSpending: "花费"}
	tall := map[app.Pane]float32{}
	for _, p := range []app.Pane{app.PaneFolders, app.PaneSpending, app.PaneGeneral, app.PaneSpending, app.PaneFolders} {
		was := d.fits
		d.do(t, names[p])
		if d.fits != was+1 {
			t.Errorf("翻到%s，窗口变了 %d 次", names[p], d.fits-was)
		}
		want := d.high
		if d.fitted(); d.high != want || d.fits != was+1 {
			t.Errorf("%s：窗口照着变成 %v 高，它又要 %v", names[p], want, d.high)
		}
		if old := tall[p]; old != 0 && old != want {
			t.Errorf("%s：上次 %v 高，这次 %v", names[p], old, want)
		}
		tall[p] = want
		for _, a := range d.AccessAll() {
			if u := a.UnclippedBounds; abs(a.Bounds.W-u.W) > 0.5 || abs(a.Bounds.H-u.H) > 0.5 || a.Bounds.Y+a.Bounds.H > d.high+0.5 {
				t.Errorf("%s：「%s」没露全，在 %v", names[p], a.Name, a.UnclippedBounds)
			}
		}
	}
	if tall[app.PaneGeneral] == tall[app.PaneSpending] {
		t.Error("几页一样高，不是照着里面的东西定的")
	}
}

// 屏幕比那一页还矮，标签留在上面，底下能滚到头。
func TestAShortScreenScrollsThePage(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, text: ui.NewSignal[float32](20)})
	const least = 420
	if d.high <= least {
		t.Fatalf("字最大的通用只要 %v 高，这条测试没用了", d.high)
	}
	d.Resize(d.wide, least)
	d.Scroll(ui.Point{X: d.wide / 2, Y: 300}, 0, 4000)
	d.Advance(settle)
	last := d.text(t, "你正看着那头鲸鱼的时候不弹。")
	tab, _ := d.AccessByRole(ui.RoleTab, "通用")
	if last.Y+last.H > least || last.H == 0 || tab.Bounds.Y < 0 || tab.Bounds.H == 0 {
		t.Errorf("滚到头，最后一行在 %v，标签在 %v", last, tab.Bounds)
	}
}

// 关了设置，关了应用，再开还是上次那一页。存的那一页没有了就停在头一页。
func TestSettingsRememberThePage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "window.json")
	saved, err := app.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	world := fake.New(func() time.Time { return noon }, 0)
	win := app.NewWindow(world.Services(), saved)
	v := app.NewSettings(world.Services(), win.Pane)
	v.Go("")
	if v.Name() != "通用" && v.Name() != "General" {
		t.Errorf("头一次打开停在「%s」", v.Name())
	}
	d := prefs(t, prefsSetup{still: true, at: win.Pane})
	d.do(t, "花费")
	if err := win.Now().Save(path); err != nil {
		t.Fatal(err)
	}
	if saved, err = app.Load(path); err != nil || saved.Pane != app.PaneSpending {
		t.Fatalf("存下的是 %q，%v", saved.Pane, err)
	}
	again := app.NewWindow(world.Services(), saved)
	if d := prefs(t, prefsSetup{still: true, at: again.Pane}); !d.HasText("一天最多花") {
		t.Errorf("再开停在：%q", d.Texts())
	}
	if d := prefs(t, prefsSetup{still: true, at: ui.NewSignal(app.Pane("whales"))}); !d.HasText("开机时打开") {
		t.Errorf("存的那一页没有了，停在：%q", d.Texts())
	}
}

// 换文字大小，设置窗口自己的字也变，窗口跟着变宽，一行放得下的一样多。
func TestSettingsFollowTheTextSize(t *testing.T) {
	d := prefs(t, prefsSetup{still: true})
	high := func() float32 { return d.text(t, "文字大小").H }
	was, now, short := high(), "标准", d.high
	size := map[string]float32{"最大": 20, "小": 12, "特大": 17, "大": 15, "标准": 13}
	for _, name := range []string{"最大", "小", "特大", "大", "标准"} {
		d.choose(t, "文字大小，"+now, name)
		d.fitted()
		if want := theme.SettingsWidth * size[name] / 13; abs(d.wide-want) > 0.01 {
			t.Errorf("%s：窗口宽 %v，应当是 %v", name, d.wide, want)
		}
		if got := high() / was; abs(got-size[name]/13) > 0.05 {
			t.Errorf("%s：字高是原来的 %v 倍", name, got)
		}
		now = name
	}
	if abs(d.high-short) > 0.01 {
		t.Errorf("换回标准，窗口要 %v 高，原来是 %v", d.high, short)
	}
}

// 字最大时每一页都没有字被挤没。
func TestLargestTextFitsEveryPane(t *testing.T) {
	for _, p := range panes {
		d := prefs(t, prefsSetup{still: true, pane: p, text: ui.NewSignal[float32](20)})
		for _, a := range d.AccessAll() {
			if a.Role != ui.RoleText && a.Bounds.W > 0 && a.Bounds.X+a.UnclippedBounds.W > d.wide+0.5 {
				t.Errorf("%s：「%s」出了窗口右边，在 %v", p, a.Name, a.UnclippedBounds)
			}
		}
	}
}

// Tab 走一圈，每一站都有名字。
func TestTabWalksTheSettings(t *testing.T) {
	for _, p := range panes {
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
			if a.Role != ui.RoleTab && a.Bounds.Y < theme.TabTop {
				t.Errorf("%s：「%s」走到时藏在工具栏底下", p, a.Name)
			}
			stops[a.Name] = true
		}
		if len(stops) < 2 {
			t.Errorf("%s：只走得到 %v", p, stops)
		}
	}
}

// 拨开关，开关自己一个像素也不动：底下的字变长变短都不能挪它。
func TestSwitchesStayPutWhenFlipped(t *testing.T) {
	d := prefs(t, prefsSetup{})
	const name = "支线做完了"
	at := d.switched(t, name)
	d.ClickAt(center(at.Bounds))
	for i := range 90 {
		d.step(1)
		if now := d.switched(t, name); !near(center(now.Bounds), center(at.Bounds)) {
			t.Fatalf("第 %d 帧，它从 %v 挪到 %v", i, at.Bounds, now.Bounds)
		}
	}
}

// 一天的上限从几档里挑，当场生效。存着的不是那几档，也列进去打着勾，不显示成别的数。
func TestTheDailyLimitIsPickedFromAMenu(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneSpending})
	purse := d.world.Services().Spending
	day := func() int64 { l, _ := purse.Limits(); return l.Day }
	d.choose(t, "一天最多花，2000 万 token", "5000 万 token")
	if day() != 50_000_000 {
		t.Errorf("上限成了 %d", day())
	}
	if err := purse.SetDay(33_000_000); err != nil {
		t.Fatal(err)
	}
	d.Advance(settle)
	d.do(t, "一天最多花，3300 万 token")
	rows := d.Menu()
	if want := []string{"1000 万 token", "2000 万 token", "3300 万 token", "5000 万 token", "1 亿 token"}; !slices.Equal(rows, want) {
		t.Errorf("能挑的是 %q", rows)
	}
}

// 花费先说占上限的几成。花过了头进度条变红，写超了多少，估的说一声。
func TestSpendingSaysHowMuchOfTheLimit(t *testing.T) {
	w := fake.New(func() time.Time { return noon }, 0)
	w.Bare()
	d := prefs(t, prefsSetup{still: true, pane: app.PaneSpending, world: w})
	if d.HasText("用了上限的 0%") || !d.HasText("今天还没花") || d.HasText("是估的") {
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
}

// 每一处写着是谁花的，点了去那条支线跟前。鲸鱼不在了的点不动。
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
	if _, ok := d.starts("走了的那头做的"); ok || !d.HasText("走了的那头做的") {
		t.Error("鲸鱼不在了，还能点，或者没列出来")
	}
	n := 0
	for _, text := range d.Texts() {
		if strings.HasSuffix(text, "%") && !strings.Contains(text, "上限") {
			n++
		}
	}
	if n != 3 {
		t.Errorf("列了 %d 处，只该列花得最多的 3 处：%q", n, d.Texts())
	}
}

// 上限旁边写着够做什么，换一档跟着变，照最近一周真做完的算。一件都没做完过就不写。
func TestTheLimitSaysWhatItIsGoodFor(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneSpending}) // 做完的两件是 42 万和 18 万
	if !d.HasText("照最近一周，大约够做 70 条支线") {
		t.Errorf("没换算：%q", d.Texts())
	}
	for n, want := range map[int64]string{3_000_000: "照最近一周，大约够做 10 条支线", 200_000: "照最近一周，不够做完一条支线"} {
		if err := d.world.Services().Spending.SetDay(n); err != nil {
			t.Fatal(err)
		}
		d.Advance(settle)
		if !d.HasText(want) {
			t.Errorf("上限是 %d，没写「%s」", n, want)
		}
	}
	w := fake.New(func() time.Time { return noon }, 0)
	w.Bare()
	d = prefs(t, prefsSetup{still: true, pane: app.PaneSpending, world: w})
	for _, text := range d.Texts() {
		if strings.Contains(text, "最近一周") {
			t.Errorf("没做完过支线，写着「%s」", text)
		}
	}
}

// 文件夹多了，那一组自己滚，窗口不再长高，滚到底最后一个也看得全。
func TestManyFoldersScrollInPlace(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneFolders})
	cab := d.world.Services().Folders
	add := func(n int) {
		t.Helper()
		for len(cab.Folders()) < n {
			if err := cab.Add(fake.Main, fmt.Sprintf("/Users/you/Projects/%02d", len(cab.Folders()))); err != nil {
				t.Fatal(err)
			}
		}
		d.Advance(settle)
		d.fitted()
	}
	add(8)
	eight := d.high
	add(9)
	nine := d.high
	add(20)
	if nine > eight+theme.RowTall || d.high != nine {
		t.Errorf("8 个时窗口高 %v，9 个 %v，20 个 %v", eight, nine, d.high)
	}
	first := d.text(t, filepath.Base(cab.Folders()[0].Path))
	d.Scroll(center(first), 0, 4000)
	d.Advance(settle)
	last := d.text(t, "19")
	if button, ok := d.AccessByRole(ui.RoleButton, "添加文件夹…"); !ok || last.H == 0 || last.Y+last.H > button.Bounds.Y {
		t.Errorf("滚到底，最后一个在 %v，添加在 %v", last, button.Bounds)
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
	d.fitted()
	at := ui.Point{X: d.wide / 2, Y: d.high / 2}
	d.DragFiles(at)
	d.Advance(settle)
	if !d.HasText("放开就添加") {
		t.Error("拖到上面，没说放开就添加")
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

// 从这里加的都给第一头鲸鱼，一个都没有时就说清是给谁加，用它现在的名字。
func TestAnEmptyFoldersPageSaysWhoseTheyWouldBe(t *testing.T) {
	const says = "加一个文件夹，%s改里面的文件就不用每次都问你。也可以把文件夹直接拖进来。"
	d := prefs(t, prefsSetup{still: true, pane: app.PaneFolders})
	if want := fmt.Sprintf(says, "小鲸"); d.HasText(want) {
		t.Errorf("已经有了还说「%s」", want)
	}
	d.world.Bare()
	for name, want := range map[string]string{"小鲸": "小鲸", "Momo": "Momo "} {
		if err := d.world.Services().Whales.Rename(fake.Main, name); err != nil {
			t.Fatal(err)
		}
		d.Advance(settle)
		if want := fmt.Sprintf(says, want); !d.HasText(want) {
			t.Errorf("没写「%s」：%q", want, d.Texts())
		}
	}
}

// 系统没让弹，那一组最上面说一声，有出口。三类各管各的，拨一个别的不动。
func TestNoticesSayWhenTheyAreBlocked(t *testing.T) {
	d := prefs(t, prefsSetup{still: true})
	open := func() bool { _, ok := d.AccessByRole(ui.RoleButton, "打开系统设置…"); return ok }
	if open() {
		t.Error("没被挡也说有问题")
	}
	d.world.SilenceNotices()
	d.Advance(settle)
	if !open() {
		t.Error("没有去系统设置的出口")
	}
	d.fitted()
	d.do(t, "自动化跑完了")
	bell := d.world.Services().Notices
	for _, k := range notices.Kinds {
		if bell.Muted(k) != (k == notices.RoutineDone) {
			t.Errorf("关了「自动化跑完了」，%s 静音是 %v", k, bell.Muted(k))
		}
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
		d.choose(t, at, name)
	}
	pick("语言，跟随系统", "English")
	if !d.HasText("Open at login") || !d.HasText("Folders") || d.HasText("开机时打开") || title != "General" {
		t.Fatalf("没换成英文，标题 %q：%q", title, d.Texts())
	}
	pick("Language, English", "简体中文")
	if !d.HasText("开机时打开") || title != "通用" {
		t.Errorf("没换回中文，标题 %q：%q", title, d.Texts())
	}
}
