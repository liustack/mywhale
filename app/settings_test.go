package app_test

import (
	"cmp"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/app/spending"
	"github.com/liustack/mywhale/theme"
)

// drawer 是一个开着的设置窗口和它背后的假数据。
type drawer struct {
	desk
	v      *app.Settings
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

// wires 记下连接器最后一次存的是什么，密钥也在里面，假数据收下就不再给出来了。
type wires struct {
	connectors.Rack
	last  connectors.Definition
	stuck bool // 改什么工具都不成
}

func (w *wires) SetTool(id int64, tool string, tier connectors.Tier) error {
	if w.stuck {
		return errors.New("存不进去")
	}
	return w.Rack.SetTool(id, tool, tier)
}

func (w *wires) Add(d connectors.Definition, everyone bool) (int64, error) {
	w.last = d
	return w.Rack.Add(d, everyone)
}

func (w *wires) Update(id int64, d connectors.Definition) error {
	w.last = d
	return w.Rack.Update(id, d)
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

func prefs(t testing.TB, o prefsSetup) *drawer {
	t.Helper()
	if o.world == nil {
		o.world = fake.New(func() time.Time { return noon }, 0)
	}
	if o.text == nil {
		o.text = ui.NewSignal[float32](theme.SizeBody)
	}
	if o.h == 0 {
		o.h = theme.SettingsHeight
	}
	sv := o.world.Services()
	got := &wires{Rack: sv.Connectors}
	sv.Connectors = got
	v := app.NewSettings(sv)
	v.Summon, v.Login, v.Text = ui.NewSignal(ui.KeyShortcut{Mods: ui.Alt, Key: ui.KeySpace}), ui.NewSignal(true), o.text
	v.Language, v.Languages = ui.NewSignal(""), apptest.Languages
	v.SetSummon, v.SetLogin, v.Recording = func(ui.KeyShortcut) error { return nil }, func(bool) error { return nil }, func(bool) {}
	v.PickFiles = func() []string { return o.picks }
	v.PickFolders = v.PickFiles
	v.Go(o.pane)
	d := &drawer{desk: desk{world: o.world}, v: v, wires: got, wide: theme.SettingsWide(o.text.Peek())}
	v.Visit = func(whale, task int64) { d.visits = append(d.visits, visit{whale, task}) }
	v.Fit = func(width, right float32) { d.left, d.wide = d.left+right-(width-d.wide), width }
	d.Tester = ui.NewTesterWith(v.View, d.wide, o.h, ui.TesterOptions{Dark: o.dark, ReduceMotion: o.still, Now: noon})
	d.SetLocale(cmp.Or(o.lang, "zh-CN"))
	v.SetLanguage = func(tag string) { d.SetLocale(cmp.Or(tag, "zh-CN")) }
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
	return d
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
		for _, p := range []app.Pane{app.PaneGeneral, app.PaneNotices, app.PaneSpending, app.PaneSkills, app.PaneConnectors, app.PaneFolders} {
			at(p, 0, nil).shoot(t, string(p)+tag)
		}
		at(app.PaneBrowser, 1100, nil).shoot(t, "browser"+tag)
		at(app.PaneComputer, 900, nil).shoot(t, "computer"+tag)
		at(app.PaneComputer, 960, (*fake.World).AgeSystem).shoot(t, "computer-old"+tag)
		at(app.PaneNotices, 0, (*fake.World).SilenceNotices).shoot(t, "notices-blocked"+tag)
		at(app.PaneBrowser, 1100, (*fake.World).LoseChrome).shoot(t, "browser-nochrome"+tag)
		for _, p := range []app.Pane{app.PaneSpending, app.PaneSkills, app.PaneConnectors, app.PaneFolders} {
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

		d = at(app.PaneSkills, 0, nil)
		d.Key(ui.Cmd, ui.KeyF)
		d.Type("报销")
		d.Advance(beat)
		d.shoot(t, "skills-none"+tag)
		d = at(app.PaneSkills, 1000, nil)
		must(d.Click("发布前检查"))
		d.Advance(beat)
		must(d.Click("所有鲸鱼"))
		d.Advance(beat)
		d.shoot(t, "skill"+tag)
		d = at(app.PaneSkills, 0, nil)
		must(d.Click("周报"))
		d.Advance(beat)
		must(d.Click("编辑…"))
		d.Advance(beat)
		d.shoot(t, "skill-edit"+tag)
		d.Key(ui.Cmd, ui.KeyA)
		d.Type("周报和月报")
		must(d.Click("取消"))
		d.Advance(beat)
		d.shoot(t, "skill-unsaved"+tag)
		d = at(app.PaneSkills, 720, nil)
		must(d.Click("新技能…"))
		d.Advance(beat)
		must(d.Click("更多"))
		d.Advance(beat)
		for field, text := range map[string]string{"名字": "每周汇总", "什么时候用": "周五下午", "怎么做": "先列三件最要紧的事。", "短名": "weekly-report"} {
			d.write(t, field, text)
		}
		must(d.Click("创建"))
		d.Advance(beat)
		d.shoot(t, "skill-wrong"+tag)

		for name, title := range map[string]string{"works": "待办清单", "broken": "账本", "trying": "笔记"} {
			d = at(app.PaneConnectors, 1240, nil)
			must(d.Click(title))
			d.Advance(beat)
			if name == "broken" {
				must(d.Click("看原话"))
				d.Advance(beat)
			}
			d.shoot(t, "connector-"+name+tag)
		}
		must(d.Click("删掉连接器…"))
		d.Advance(beat)
		d.shoot(t, "connector-delete"+tag)
		d = at(app.PaneConnectors, 0, nil)
		must(d.Click("待办清单"))
		d.Advance(beat)
		must(d.Click("编辑…"))
		d.Advance(beat)
		d.shoot(t, "connector-edit"+tag)
		d = at(app.PaneConnectors, 0, nil)
		must(d.Click("新连接器…"))
		d.Advance(beat)
		d.shoot(t, "connector-new"+tag)
		d.SetClipboard(`{"mcpServers":{"calendar":{"command":"npx","args":["-y","calendar-mcp","--dir","/Users/you/日历 归档"],"env":{"CALENDAR_TOKEN":"<your token>","LANG":"zh"}}}}`)
		d.Key(ui.Cmd, ui.KeyV)
		d.Advance(beat)
		d.shoot(t, "connector-pasted"+tag)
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

func (d *drawer) connector(t *testing.T, title string) connectors.Connector {
	t.Helper()
	all := d.world.Services().Connectors.Connectors()
	i := slices.IndexFunc(all, func(c connectors.Connector) bool { return c.Title == title })
	if i < 0 {
		t.Fatalf("没有连接器「%s」", title)
	}
	return all[i]
}

func (d *drawer) switched(t *testing.T, name string) ui.AccessInfo {
	t.Helper()
	a, ok := d.AccessByRole(ui.RoleSwitch, name)
	if !ok {
		t.Fatalf("没有「%s」的开关", name)
	}
	return a
}

// 每一页都能用键盘走到，标题跟着换，退回来还在原来那一行。
func TestSettingsByKeyboard(t *testing.T) {
	d := prefs(t, prefsSetup{still: true})
	var titles []string
	d.v.Title = func(s string) { titles = append(titles, s) }
	d.do(t, "通用")
	for range 7 {
		d.Key(0, ui.KeyDown)
		d.Advance(settle)
	}
	if got := strings.Join(titles, " "); got != "通知 花费 技能 连接器 浏览器 操作电脑 文件夹" {
		t.Errorf("往下走过的是：%s", got)
	}
	d.v.Go(app.PaneSkills)
	d.Advance(settle)
	d.do(t, "周报")
	if d.v.Name() != "技能" || !slices.Contains(titles, "周报") {
		t.Errorf("进了一个技能，标题是 %v", titles[len(titles)-1])
	}
	d.Key(ui.Cmd, ui.KeyBracketLeft)
	d.Advance(settle)
	if a, ok := d.focused(); !ok || !strings.HasPrefix(a.Name, "周报") {
		t.Errorf("退回列表，焦点在「%s」，不在刚才那一行", a.Name)
	}
	d.Key(0, ui.KeyEnter)
	d.Advance(settle)
	if titles[len(titles)-1] != "周报" {
		t.Error("在那一行按回车，没进去")
	}
	d.Key(0, ui.KeyEscape)
	d.Advance(settle)
	if titles[len(titles)-1] != "技能" {
		t.Error("按 Esc，没退回列表")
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
	for _, p := range []app.Pane{app.PaneGeneral, app.PaneNotices, app.PaneSpending, app.PaneSkills, app.PaneConnectors, app.PaneBrowser, app.PaneComputer, app.PaneFolders} {
		d := prefs(t, prefsSetup{still: true, pane: p, text: ui.NewSignal[float32](20), h: 2400})
		d.shoot(t, string(p)+"-largest")
		for _, a := range d.AccessAll() {
			if a.Role != ui.RoleText && a.Bounds.W > 0 && a.Bounds.X+a.UnclippedBounds.W > d.wide+0.5 {
				t.Errorf("%s：「%s」出了窗口右边，在 %v", p, a.Name, a.UnclippedBounds)
			}
		}
	}
}

// 字放大，行首图标也放大，字和底下的说明一起往右让，不和图标挤在一起。
func TestLeadGrowsWithTheText(t *testing.T) {
	for _, size := range []float32{12, theme.SizeBody, 20} {
		d := prefs(t, prefsSetup{still: true, pane: app.PaneSkills, text: ui.NewSignal(size), h: 1600})
		d.do(t, "发布前检查")
		edge := d.text(t, "鲸鱼只凭这一句决定要不要翻开它。").X
		want := edge + theme.MD + theme.LeadBox*size/theme.SizeBody + theme.SM
		for _, s := range []string{"夜里的构建", "没装上"} {
			if x := d.text(t, s).X; x < want-0.5 || x > want+0.5 {
				t.Errorf("%v 号字，「%s」从 %v 起，该从 %v 起", size, s, x, want)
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
	for _, p := range []app.Pane{app.PaneGeneral, app.PaneNotices, app.PaneSpending, app.PaneSkills, app.PaneConnectors, app.PaneBrowser, app.PaneComputer, app.PaneFolders} {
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
		{app.PaneNotices, "", "后台任务做完了"}, {app.PaneSkills, "发布前检查", "夜里的构建"}, {app.PaneSkills, "发布前检查", "所有鲸鱼"},
		{app.PaneConnectors, "待办清单", "1.4 发版"}, {app.PaneConnectors, "待办清单", "Podcast"}, {app.PaneBrowser, "", "小鲸"}, {app.PaneComputer, "", "小鲸"},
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

// beside 是一头鲸鱼那一行，开关左边写着的字。
func (d *drawer) beside(t *testing.T, whale string) string {
	t.Helper()
	row := d.switched(t, whale).Bounds
	out := ""
	for _, a := range d.AccessAll() {
		if at := center(a.Bounds); a.Role == ui.RoleText && a.Name != whale && at.X < row.X && at.X > theme.SettingsSide && abs(at.Y-(row.Y+row.H/2)) < 4 {
			out += a.Name
		}
	}
	return out
}

// 开着的技能，只有真拿到了才什么都不写。还没拿到、没拿到，都有话，没拿到的说原因，能再试。
func TestOnlySkillsInForceGoUnmarked(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneSkills, h: 1200})
	quiet := func(when string) {
		t.Helper()
		for _, u := range d.world.Services().Skills.Uses(1002) {
			name := d.named(u.Whale)
			if got := d.beside(t, name); (got == "") != (u.State == skills.InForce || u.State == skills.Off) {
				t.Errorf("%s：%s 是 %s，写着「%s」", when, name, u.State, got)
			}
		}
	}
	d.do(t, "发布前检查")
	quiet("一开始")
	if got := d.beside(t, "夜里的构建"); got != "没生效" || !d.HasText("没装上") {
		t.Errorf("没拿到的写着「%s」，原因要写「没装上」", got)
	}
	d.do(t, "再试一次")
	if got := d.beside(t, "夜里的构建"); got != "下次说话时生效" {
		t.Errorf("再试以后，拿到之前写着「%s」", got)
	}
	quiet("在等")
	d.after()
	quiet("拿到了")
}

// 某头鲸鱼的开关拨回和大家一样，它就又跟着大家了，不留下单独设过的痕迹。
func TestAWhaleGoesBackToEveryonesSetting(t *testing.T) {
	for _, c := range []struct {
		pane  app.Pane
		title string
		on    func(sv app.Services) (on, own bool)
	}{
		{app.PaneConnectors, "待办清单", func(sv app.Services) (bool, bool) {
			for _, u := range sv.Connectors.OfWhale(fake.Main) {
				if u.Connector == 1102 {
					return u.State != connectors.Off, u.Own
				}
			}
			return false, false
		}},
		{app.PaneSkills, "周报", func(sv app.Services) (bool, bool) {
			for _, u := range sv.Skills.OfWhale(fake.Main).Uses {
				if u.Skill == 1001 {
					return u.State != skills.Off, u.Own
				}
			}
			return false, false
		}},
	} {
		d := prefs(t, prefsSetup{still: true, pane: c.pane, h: 1400})
		is := func(when string, on, own bool) {
			t.Helper()
			d.after()
			if gotOn, gotOwn := c.on(d.world.Services()); gotOn != on || gotOwn != own {
				t.Errorf("%s，%s：开着 %v，单独设过 %v", c.title, when, gotOn, gotOwn)
			}
			if d.HasText("跟着所有鲸鱼") {
				t.Errorf("%s，%s：还写着「跟着所有鲸鱼」", c.title, when)
			}
		}
		d.do(t, c.title)
		is("一开始", true, false)
		d.ClickAt(center(d.switched(t, "小鲸").Bounds))
		is("单独关掉", false, true)
		d.ClickAt(center(d.switched(t, "小鲸").Bounds))
		is("拨回来", true, false)
		d.ClickAt(center(d.switched(t, "所有鲸鱼").Bounds))
		is("大家都关了", false, false)
		d.ClickAt(center(d.switched(t, "小鲸").Bounds))
		is("只开给它", true, true)
	}
}

// 没拿到技能的再试一次，不会顺手把它变成单独设过。
func TestTryingASkillAgainKeepsItWithEveryone(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneSkills, h: 1400})
	lib := d.world.Services().Skills
	if err := errors.Join(lib.SetForEveryone(1002, true), lib.Follow(1002, fake.Builds)); err != nil {
		t.Fatal(err)
	}
	d.do(t, "发布前检查", "再试一次")
	for _, u := range lib.Uses(1002) {
		if u.Whale == fake.Builds && u.Own {
			t.Errorf("再试以后是 %+v", u)
		}
	}
}

// 同一个动作只有一种叫法，按钮和小窗口的标题都是。
func TestSettingsCallTheSameThingTheSame(t *testing.T) {
	for _, c := range []struct {
		pane              app.Pane
		title, fresh      string
		create, keep, bin string
	}{
		{app.PaneSkills, "周报", "新技能…", "创建", "存储", "删掉技能"},
		{app.PaneConnectors, "待办清单", "新连接器…", "创建并试连", "存储并试连", "删掉连接器…"},
	} {
		d := prefs(t, prefsSetup{still: true, pane: c.pane, h: 1400})
		has := func(name string) {
			t.Helper()
			if _, ok := d.AccessByRole(ui.RoleButton, name); !ok {
				t.Errorf("%s：没有「%s」", c.pane, name)
			}
		}
		d.do(t, c.fresh)
		has(c.create)
		d.do(t, "取消", c.title)
		has(c.bin)
		d.do(t, "编辑…")
		has(c.keep)
		if !d.HasText("编辑「" + c.title + "」") {
			t.Errorf("%s：小窗口的标题没写编辑的是哪一个", c.pane)
		}
	}
}

// 删技能能撤销，开给谁也照原样。
func TestDeletedSkillComesBackAsItWas(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneSkills, h: 1200})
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
		d.do(t, title, "删掉技能")
		if len(on(title)) != 0 || !d.HasText("删掉了「"+title+"」") {
			t.Fatalf("「%s」没删掉", title)
		}
		d.do(t, "撤销")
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

// 窗口拉到最矮，填表的小窗口也装得下：按钮一直看得见，走到哪一格哪一格就滚出来。
func TestFormsFitTheShortestWindow(t *testing.T) {
	for _, c := range []struct {
		pane        app.Pane
		open, press string
		last        string
	}{{app.PaneSkills, "新技能…", "创建", "短名"}, {app.PaneConnectors, "新连接器…", "创建并试连", "短名"}} {
		d := prefs(t, prefsSetup{still: true, pane: c.pane, h: theme.SettingsLeast})
		d.do(t, c.open)
		whole := func(a ui.AccessInfo) bool {
			return a.Bounds.H > 0 && abs(a.Bounds.H-a.UnclippedBounds.H) < 0.01 && a.Bounds.Y >= 0 && a.Bounds.Y+a.Bounds.H <= theme.SettingsLeast
		}
		if b, ok := d.AccessByRole(ui.RoleButton, c.press); !ok || !whole(b) {
			t.Errorf("「%s」在 %v，看不全", c.press, b.UnclippedBounds)
		}
		to := func(name string) {
			for range 20 {
				if a, ok := d.focused(); ok && a.Name == name {
					break
				}
				d.Key(0, ui.KeyTab)
				d.Advance(settle)
			}
		}
		to("更多")
		d.Key(0, ui.KeySpace)
		d.Advance(settle)
		to(c.last)
		if a, ok := d.focused(); !ok || a.Name != c.last || !whole(a) {
			t.Errorf("Tab 走到「%s」，它在 %v，看得见的是 %v", a.Name, a.UnclippedBounds, a.Bounds)
		}
		d.shoot(t, "form-short-"+string(c.pane))
	}
}

// 短名收在「更多」里。因为它没存成的时候自己打开，看得见才改得了。
func TestAWrongShortNameShowsItself(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneSkills, h: 900})
	d.do(t, "新技能…")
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
	d := prefs(t, prefsSetup{still: true, pane: app.PaneSkills})
	d.do(t, "周报", "编辑…", "取消")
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
	d := prefs(t, prefsSetup{still: true, pane: app.PaneSkills, h: 900, picks: []string{file}})
	d.do(t, "新技能…")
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
		if u.State != skills.Off {
			t.Error("新写的技能自己就开给了鲸鱼")
		}
	}
}

// 存过的密钥界面上看不到，空着存下就是不改。
func TestStoredSecretsStayStored(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneConnectors, h: 900})
	d.do(t, "待办清单", "编辑…")
	if a, ok := d.AccessByRole(ui.RoleTextField, "Authorization 的内容"); !ok || a.Value != "" || a.Placeholder != "已经存着，空着就不改" {
		t.Errorf("密钥那一格是「%s」，提示是「%s」", a.Value, a.Placeholder)
	}
	got := d.wires
	d.write(t, "网址", "https://issues.example.com/v2")
	d.do(t, "存储并试连")
	want := connectors.Value{Name: "Authorization", Secret: true}
	if len(got.last.Values) != 1 || got.last.Values[0] != want || got.last.URL != "https://issues.example.com/v2" {
		t.Errorf("存下的是 %+v", got.last)
	}
}

// 粘一段各家文档里的配置，几格一次填好，占位子的不当成密钥，像密钥的自己勾上。
func TestPastedConfigFillsTheForm(t *testing.T) {
	for text, want := range map[string]connectors.Definition{
		`{"mcpServers":{"calendar":{"command":"npx","args":["-y","calendar-mcp","--dir","/Users/you/日历 归档"],"env":{"CALENDAR_TOKEN":"<your token>","LANG":"zh"}}}}`: {
			Name: "calendar", Title: "calendar", Transport: connectors.Program, Command: "npx", Args: []string{"-y", "calendar-mcp", "--dir", "/Users/you/日历 归档"},
			Values: []connectors.Value{{Name: "CALENDAR_TOKEN", Secret: true}, {Name: "LANG", Value: "zh"}}},
		`"docs": {"url": "https://docs.example.com/mcp", "headers": {"Authorization": "Bearer abc"}},`: {
			Name: "docs", Title: "docs", Transport: connectors.Web, URL: "https://docs.example.com/mcp", Values: []connectors.Value{{Name: "Authorization", Value: "Bearer abc", Secret: true}}},
	} {
		d := prefs(t, prefsSetup{still: true, pane: app.PaneConnectors, h: 900})
		got := d.wires
		d.do(t, "新连接器…")
		d.SetClipboard(text)
		d.Key(ui.Cmd, ui.KeyV)
		d.Advance(settle)
		if want.Values[0].Value != "" && slices.Contains(d.Texts(), want.Values[0].Value) {
			t.Error("粘进来的密钥原样写在界面上")
		}
		d.do(t, "创建并试连")
		if !reflect.DeepEqual(got.last, want) {
			t.Errorf("存下的是 %+v\n应当是 %+v", got.last, want)
		}
	}
	// 占位子前面照抄的字替你写上，光标就在要填的那一格。
	d := prefs(t, prefsSetup{still: true, pane: app.PaneConnectors, h: 900})
	d.do(t, "新连接器…")
	d.SetClipboard("```json\n{“mcpServers”: {\"tracker\": {\"url\": \"https://tracker.example.com/mcp\", \"headers\": {\"Authorization\": \"Bearer YOUR_API_KEY\"},}}}\n```")
	d.Key(ui.Cmd, ui.KeyV)
	d.Advance(settle)
	if a, ok := d.focused(); !ok || a.Name != "Authorization 的内容" || !d.HasText("照配置填好了，看看下面对不对") {
		t.Errorf("粘完光标在「%s」", a.Name)
	}
	d.Type("tr-123")
	d.do(t, "创建并试连")
	if want := []connectors.Value{{Name: "Authorization", Value: "Bearer tr-123", Secret: true}}; !slices.Equal(d.wires.last.Values, want) {
		t.Errorf("存下的密钥是 %+v", d.wires.last.Values)
	}
	// 只给一个网址，或者一行命令，也认。认不出的说一声，字留着。
	for text, want := range map[string]connectors.Definition{
		"https://mcp.notion.com/mcp": {Title: "notion", Transport: connectors.Web, URL: "https://mcp.notion.com/mcp"},
		"npx -y @acme/notes-mcp@1.2": {Title: "notes-mcp", Transport: connectors.Program, Command: "npx", Args: []string{"-y", "@acme/notes-mcp@1.2"}},
	} {
		d := prefs(t, prefsSetup{still: true, pane: app.PaneConnectors, h: 900})
		d.do(t, "新连接器…")
		d.SetClipboard(text)
		d.Key(ui.Cmd, ui.KeyV)
		d.Advance(settle)
		d.do(t, "创建并试连")
		if !reflect.DeepEqual(d.wires.last, want) {
			t.Errorf("粘了 %s，存下的是 %+v", text, d.wires.last)
		}
	}
	d = prefs(t, prefsSetup{still: true, pane: app.PaneConnectors, h: 900})
	d.do(t, "新连接器…")
	d.SetClipboard("先去官网注册")
	d.Key(ui.Cmd, ui.KeyV)
	d.Advance(settle)
	if a, _ := d.AccessByRole(ui.RoleTextField, "配置"); a.Value != "先去官网注册" || !d.HasText("认不出这一段。应当是带花括号的一整段，或者一个网址、一行命令") {
		t.Errorf("粘了不认得的，大框里是「%s」", a.Value)
	}
	d.do(t, "取消")

	d = prefs(t, prefsSetup{still: true, pane: app.PaneConnectors, h: 900})
	d.do(t, "新连接器…")
	d.SetClipboard(`{"mcpServers":{"a":{"command":"a"},"b":{"command":"b"}}}`)
	d.Key(ui.Cmd, ui.KeyV)
	d.Advance(settle)
	if !d.HasText("这段配置里不止一个连接器，一次粘一个") {
		t.Error("一次粘了两个，没说")
	}
}

// 命令照原样来回：引号里的空格、引号、反斜杠都不丢。
func TestCommandsSurviveTheForm(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneConnectors, h: 900})
	got := d.wires
	for line, want := range map[string][]string{
		`npx -y a`: {"npx", "-y", "a"}, `run "a b" 'c d' e\ f`: {"run", "a b", "c d", "e f"}, `run "" x`: {"run", "", "x"},
		`run 'it'\''s' "say \"hi\""`: {"run", "it's", `say "hi"`}, `run 'C:\dir'`: {"run", `C:\dir`},
	} {
		d.do(t, "新连接器…", "这台电脑上的程序")
		d.write(t, "名字", "试")
		d.write(t, "命令", line)
		d.do(t, "创建并试连")
		if all := append([]string{got.last.Command}, got.last.Args...); !slices.Equal(all, want) {
			t.Errorf("%s 拆成了 %q", line, all)
		}
		d.do(t, "编辑…") // 再打开，拼回来的那一行存下去还是一样
		d.write(t, "名字", "再试")
		d.do(t, "存储并试连")
		if all := append([]string{got.last.Command}, got.last.Args...); !slices.Equal(all, want) {
			t.Errorf("%s 来回一趟成了 %q", line, all)
		}
		d.do(t, "返回")
	}
}

// 只有连上了才什么都不写。连不上给原因和对方的原话。重试只有「试连」那一处，按一次大家都重试。
func TestOnlyReadyConnectorsGoUnmarked(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneConnectors, h: 1400})
	quiet := func(when string) {
		t.Helper()
		ready := 0
		for _, w := range d.world.Services().Whales.Whales() {
			for _, u := range d.world.Services().Connectors.OfWhale(w.ID) {
				if u.Connector != 1102 {
					continue
				}
				if u.State == connectors.Ready {
					ready++
				}
				if got := d.beside(t, w.Name); (got == "") != (u.State == connectors.Ready || u.State == connectors.Off) {
					t.Errorf("%s：%s 是 %s，写着「%s」", when, w.Name, u.State, got)
				}
			}
		}
		if when == "一开始" && ready == 0 {
			t.Error("一头连上的都没有，测不出什么")
		}
	}
	d.do(t, "待办清单")
	quiet("一开始")
	for whale, want := range map[string]string{"1.4 发版": "连不上", "夜里的构建": "少 1 个工具", "练口语": "下次说话时生效"} {
		if got := d.beside(t, whale); got != want {
			t.Errorf("%s 写着「%s」，应当是「%s」", whale, got, want)
		}
	}
	if !d.HasText("它不会自己重连，要再试连一次") || !d.HasText("用不了：list_issues") {
		t.Error("连不上和缺了一部分的没说清")
	}
	again := 0
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "再试一次" {
			again++
		}
	}
	if again != 1 {
		t.Errorf("一页里有 %d 颗「再试一次」", again)
	}
	d.do(t, "再试一次")
	d.until(t, "正在试", func() bool { return d.connector(t, "待办清单").Trial == connectors.Trying }) // 试连在旁边做
	d.Advance(settle)
	quiet("正在试")
	d.do(t, "返回", "账本")
	if !d.HasText("密钥不对，或者过期了") || d.HasText("Unauthorized") {
		t.Error("连不上，应当说原因，原话先收着")
	}
	d.do(t, "看原话")
	if !d.HasText("Unauthorized") {
		t.Error("点开看不到原话")
	}
}

// tier 点一个工具的一档。
func (d *drawer) tier(t *testing.T, tool, tier string) {
	t.Helper()
	group, ok := d.AccessByRole(ui.RoleRadioGroup, tool)
	if !ok {
		t.Fatalf("没有「%s」那一行", tool)
	}
	for _, a := range d.AccessAll() {
		if at := center(a.Bounds); a.Role == ui.RoleRadio && a.Name == tier && at.X >= group.Bounds.X && at.X <= group.Bounds.X+group.Bounds.W && at.Y >= group.Bounds.Y && at.Y <= group.Bounds.Y+group.Bounds.H {
			d.ClickAt(at)
			d.Advance(settle)
			return
		}
	}
	t.Fatalf("「%s」没有「%s」这一档", tool, tier)
}

// 每个工具三档，点哪档就是哪档。一组能一次关掉，打开时回到该有的那一档。
func TestToolsHaveThreeTiers(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneConnectors, h: 1400})
	d.do(t, "待办清单")
	is := func(what, list, create, drop string) {
		t.Helper()
		want := map[string]string{"list_issues": list, "create_issue": create, "delete_issue": drop}
		for _, tool := range d.connector(t, "待办清单").Tools {
			if string(tool.Tier) != want[tool.Name] {
				t.Errorf("%s：%s 是 %q，应当是 %q", what, tool.Name, tool.Tier, want[tool.Name])
			}
		}
	}
	is("一开始", "direct", "ask", "off")
	d.tier(t, "Delete an issue for good", "先问我")
	is("点了先问我", "direct", "ask", "ask")
	d.tier(t, "Create an issue", "直接用")
	is("点了直接用", "direct", "direct", "ask")
	d.tier(t, "Create an issue", "先问我")
	is("又点回先问我", "direct", "ask", "ask")
	d.do(t, "全部关掉") // 头一组是能改东西的
	is("关掉能改东西的一组", "direct", "off", "off")
	d.do(t, "全部打开")
	is("再打开", "direct", "ask", "ask")
}

// 外接的工具，看得懂的说明在上，对方起的名字在下。内置浏览器的工具都是中文名，
// 改成直接用的那几个，上面当场说它们不会先问。
func TestToolsReadLikeWords(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneConnectors, h: 1400})
	d.do(t, "待办清单")
	if d.text(t, "Create an issue").Y > d.text(t, "create_issue").Y {
		t.Error("说明应当在名字上面")
	}
	d = prefs(t, prefsSetup{still: true, pane: app.PaneBrowser, h: 1400})
	for _, text := range d.Texts() {
		if strings.Contains(text, "browser_") {
			t.Errorf("界面上写着「%s」", text)
		}
	}
	if !d.HasText("点什么、填什么，每次先问你") {
		t.Error("没说每次先问")
	}
	d.tier(t, "点一下", "直接用")
	if !d.HasText("「点一下」不会先问你") || d.HasText("点什么、填什么，每次先问你") {
		t.Error("改成直接用，上面没说它不会先问")
	}
	d.tier(t, "打字", "直接用")
	if !d.HasText("「点一下」「打字」不会先问你") {
		t.Error("又改了一个，上面没跟着变")
	}
}

// 改不成的时候，那一档要弹回来，不能看着像改成了。
func TestATierThatFailsGoesBack(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneConnectors, h: 1400})
	d.do(t, "待办清单")
	d.wires.stuck = true
	d.tier(t, "Create an issue", "直接用")
	if !d.HasText("没改成") {
		t.Error("没说没改成")
	}
	d.wires.stuck = false
	d.tier(t, "Create an issue", "直接用")
	for _, tool := range d.connector(t, "待办清单").Tools {
		if tool.Name == "create_issue" && tool.Tier != connectors.ToolDirect {
			t.Errorf("弹回来以后再点，成了 %q", tool.Tier)
		}
	}
}

// 删连接器收不回来，先问，取消就什么都没动。
func TestDeletingAConnectorAsksFirst(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneConnectors, h: 1400})
	d.do(t, "账本", "删掉连接器…")
	if !d.HasText("它的密钥也从钥匙串里删掉，收不回来。") {
		t.Error("没说密钥也会删掉")
	}
	d.do(t, "取消")
	d.connector(t, "账本")
	d.do(t, "删掉连接器…", "删掉")
	if d.HasText("账本") {
		t.Error("删了还在")
	}
}

// 浏览器没装 Chrome 有出口，装好再试。
func TestBrowserWithoutChromeHasAWayOut(t *testing.T) {
	w := fake.New(func() time.Time { return noon }, 0)
	w.LoseChrome()
	d := prefs(t, prefsSetup{still: true, pane: app.PaneBrowser, world: w})
	d.do(t, "去下载")
	if got := d.OpenedURLs(); len(got) != 1 || got[0] != "https://www.google.com/chrome/" {
		t.Errorf("打开了 %v", got)
	}
	d.do(t, "再试一次")
	d.until(t, "正在试", func() bool { return d.connector(t, "浏览器").Trial == connectors.Trying })
	d.after()
	if d.HasText("这台电脑没装 Google Chrome") {
		t.Error("试成了还说没装")
	}
}

// 系统太旧，操作电脑的开关都灰着，并说要多新。够新就写明权限给谁。
func TestComputerSaysWhoGetsTheRights(t *testing.T) {
	d := prefs(t, prefsSetup{still: true, pane: app.PaneComputer, h: 1000})
	for _, want := range []string{"给「DSH Computer Use」，不是给 mywhale", "这里看不出你给没给。没给的话它动不了手，会在对话里告诉你。", "它能删、能发、能下单，每一步不再问你。密码和银行这类应用别答应。"} {
		if !d.HasText(want) {
			t.Errorf("没说「%s」", want)
		}
	}
	if first, last := d.text(t, "答应一个应用，就是答应它在里面做任何事"), d.text(t, "它看得到你的屏幕，能点、能打字"); first.Y > last.Y || first.Y > d.text(t, "头一次动每个应用之前，会在对话里问你").Y {
		t.Error("后果最重的那条应当排第一")
	}
	for _, on := range []string{"打开", "关掉"} { // 关掉也要等，换上之前它还动得了
		d.do(t, "小鲸")
		if got := d.beside(t, "小鲸"); got != "下次说话时生效" {
			t.Errorf("%s，还没换上，写着「%s」", on, got)
		}
		d.after()
		if got := d.beside(t, "小鲸"); got != "" {
			t.Errorf("%s，换上了还写着「%s」", on, got)
		}
	}
	w := fake.New(func() time.Time { return noon }, 0)
	w.AgeSystem()
	old := prefs(t, prefsSetup{still: true, pane: app.PaneComputer, h: 1000, world: w})
	if !old.HasText("要 macOS 14 或更新的。") || !old.switched(t, "小鲸").Disabled {
		t.Error("系统太旧，开关应当灰着，并说要多新")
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
