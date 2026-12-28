package app_test

import (
	"cmp"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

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

func (w *wires) SetTools(id int64, reads bool, tier connectors.Tier) error {
	if w.stuck {
		return errors.New("存不进去")
	}
	return w.Rack.SetTools(id, reads, tier)
}

func (w *wires) Add(d connectors.Definition, everyone bool) (int64, error) {
	w.last = d
	return w.Rack.Add(d, everyone)
}

func (w *wires) Update(id int64, d connectors.Definition) error {
	w.last = d
	return w.Rack.Update(id, d)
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

// connectorsIn 开着连接器窗口。
func connectorsIn(t testing.TB, o prefsSetup) *drawer {
	t.Helper()
	o = o.filled()
	sv := o.world.Services()
	d := &drawer{desk: desk{world: o.world}, wires: &wires{Rack: sv.Connectors}}
	sv.Connectors = d.wires
	d.plugs = app.NewConnectorsWindow(sv, o.text)
	d.mount(t, o, d.plugs.View, theme.LibraryWidth, cmp.Or(o.h, theme.LibraryHeight))
	return d
}

// said 是名字以 name 开头的那个控件后面写着什么。
func (d *drawer) said(t *testing.T, name string) string {
	t.Helper()
	for _, a := range d.AccessAll() {
		if words, ok := strings.CutPrefix(a.Name, name+"，"); ok {
			return words
		}
	}
	t.Fatalf("没有「%s」那个菜单：%q", name, d.Texts())
	return ""
}

// gang 把一组工具拨到一档。
func (d *drawer) gang(t *testing.T, group, tier string) error {
	t.Helper()
	d.do(t, group+"，"+d.said(t, group))
	err := d.ChooseMenuItem(tier)
	d.CloseMenu()
	d.Advance(settle)
	return err
}

// tiers 是一个连接器的每个工具此刻是哪一档。
func (d *drawer) tiers(t *testing.T, title string) map[string]connectors.Tier {
	t.Helper()
	out := map[string]connectors.Tier{}
	for _, tool := range d.connector(t, title).Tools {
		out[tool.Name] = tool.Tier
	}
	return out
}

// 自带的几样固定在最上面，一个都没接、没开过也在。上下键跳过分组标题，右边跟着换。
func TestTheBuiltInOnesHeadTheConnectors(t *testing.T) {
	w := fake.New(func() time.Time { return noon }, 0)
	w.Bare()
	d := connectorsIn(t, prefsSetup{still: true, world: w})
	if !d.row(t, "浏览器").Selected || !d.HasText("看网页不问你，要在上面动手先问你") {
		t.Errorf("一打开没停在浏览器：%q", d.Texts())
	}
	for _, want := range []string{"自带的", "让鲸鱼用浏览器", "把待办清单、笔记、账本这些接进来，鲸鱼就能自己去查、去改。能改东西的，用之前先问你。"} {
		if !d.HasText(want) {
			t.Errorf("一个都没接，没写「%s」：%q", want, d.Texts())
		}
	}
	if d.HasText("它的工具") {
		t.Errorf("一个都没接，多出了空的一组：%q", d.Texts())
	}
	d.Key(0, ui.KeyDown)
	d.Advance(settle)
	if !d.row(t, "操作电脑").Selected || !d.HasText("它看得到你的屏幕，能点、能打字") {
		t.Errorf("往下一个，没到操作电脑：%q", d.Texts())
	}
	d.tidy(t)

	d = connectorsIn(t, prefsSetup{still: true})
	var walked []string
	for range 7 {
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleListItem && a.Selected {
				walked = append(walked, a.Name)
			}
		}
		d.Key(0, ui.KeyDown)
		d.Advance(settle)
	}
	if want := []string{"浏览器", "操作电脑", "日历", "提醒事项", "待办清单，连不上", "账本，连不上", "笔记，正在试"}; !slices.Equal(walked, want) {
		t.Errorf("往下走过的是 %q，应当是 %q", walked, want)
	}
}

// 从别处来，一次就停在那一个上，窗口开没开过都一样。新接一个就弹出表单。
func TestConnectorsWindowOpensAtTheOne(t *testing.T) {
	world := fake.New(func() time.Time { return noon }, 0)
	v := app.NewConnectorsWindow(world.Services(), ui.NewSignal[float32](theme.SizeBody))
	v.Show(connectors.At{ID: 1102})
	d := &drawer{desk: desk{world: world}, plugs: v}
	d.mount(t, prefsSetup{}, v.View, theme.LibraryWidth, theme.LibraryHeight)
	if !d.row(t, "待办清单").Selected {
		t.Error("没开过的窗口没停在待办清单")
	}
	v.Show(connectors.At{ID: connectors.ComputerID})
	d.Advance(settle)
	if !d.row(t, "操作电脑").Selected {
		t.Error("没停在操作电脑")
	}
	v.Show(connectors.At{New: true})
	d.Advance(settle)
	if !d.HasText("新建连接器") {
		t.Errorf("没弹出表单：%q", d.Texts())
	}
}

// 好好的连接器只有一行小字：在哪，什么时候试过。不好的才放大，说清哪几头用不了、为什么。
// 重试只有一处，按一次大家都重试。
func TestAConnectorSaysWhatIsWrong(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: 1400})
	d.pick(t, "待办清单")
	for _, want := range []string{"issues.example.com", "1.4 发版连不上", "它不会自己重连，要再试一次", "夜里的构建少 1 个工具", "用不了：list_issues", "下次跟练口语说话时生效"} {
		if !d.HasText(want) {
			t.Errorf("没写「%s」：%q", want, d.Texts())
		}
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
	d.until(t, "正在试", func() bool { return d.connector(t, "待办清单").Trial == connectors.Trying }) // 在旁边试
	d.Advance(settle)
	if d.row(t, "待办清单").Name != "待办清单，正在试" || d.HasText("1.4 发版连不上") {
		t.Errorf("正在试的时候写着 %q", d.Texts())
	}
	d.after()
	if d.row(t, "待办清单").Name != "待办清单" || slices.Contains(d.Texts(), "连接") || d.HasText("1.4 发版连不上") || !d.HasText("issues.example.com") {
		t.Errorf("好好的还写着 %q", d.Texts())
	}

	d.pick(t, "账本")
	if !d.HasText("密钥不对，或者过期了") || d.HasText("Unauthorized") {
		t.Error("连不上，应当说原因，原话先收着")
	}
	d.do(t, "看原话")
	if !d.HasText("Unauthorized") {
		t.Error("点开看不到原话")
	}
}

// 谁能用是一个菜单，写的字跟着实情走。工具全关着，开了也没用，要说一声。
func TestWhoCanUseAConnector(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: 1400})
	says := func(want string) {
		t.Helper()
		d.after()
		if got := d.who(t); got != want {
			t.Errorf("谁能用写着「%s」，应当是「%s」", got, want)
		}
	}
	d.pick(t, "待办清单")
	says("所有鲸鱼，除了「Podcast」")
	d.give(t, "Podcast")
	says("所有鲸鱼")
	d.give(t, "所有鲸鱼，包括以后新建的")
	says("还没给谁")
	d.give(t, "小鲸")
	says("只有「小鲸」")
	if d.HasText("没生效：工具都关着") {
		t.Error("还有工具开着，就说没生效")
	}
	for _, group := range []string{"能改东西的", "只看不改的"} {
		if err := d.gang(t, group, "关"); err != nil {
			t.Fatal(err)
		}
	}
	if !d.HasText("没生效：工具都关着") {
		t.Errorf("工具全关着，没说它没生效：%q", d.Texts())
	}
	d.tidy(t)
}

// 整组改：单独关过的一直关着，全关着时只能先拨回「先问我」，不能一步到「直接用」。
func TestAGroupOfToolsHasItsRules(t *testing.T) {
	const group = "能改东西的"
	d := connectorsIn(t, prefsSetup{still: true, h: 1400})
	d.pick(t, "待办清单")
	is := func(what, menu string, create connectors.Tier) {
		t.Helper()
		if got := d.said(t, group); got != menu {
			t.Errorf("%s，菜单写着「%s」，应当是「%s」", what, got, menu)
		}
		at := d.tiers(t, "待办清单")
		if at["create_issue"] != create || at["delete_issue"] != connectors.ToolOff || at["list_issues"] != connectors.ToolDirect {
			t.Errorf("%s，三个工具是 %v", what, at)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	is("一开始", "先问我", connectors.ToolAsk)
	if !d.HasText("2 个，1 个关着") || !d.HasText("1 个，对方说只看不改") {
		t.Errorf("组底下写着 %q", d.Texts())
	}
	must(d.gang(t, group, "直接用"))
	is("改成直接用", "直接用", connectors.ToolDirect)
	must(d.gang(t, group, "关"))
	is("整组关掉", "关", connectors.ToolOff)
	if err := d.gang(t, group, "直接用"); err == nil {
		t.Error("全关着，一步就能到直接用")
	}
	is("点不动的直接用", "关", connectors.ToolOff)
	must(d.gang(t, group, "先问我"))
	is("拨回先问我", "先问我", connectors.ToolAsk)

	// 剩下的一个也单独关掉，就没有能一起拨回来的了。
	d.do(t, "逐个设置")
	d.tier(t, "Create an issue", "关")
	if err := d.gang(t, group, "先问我"); err == nil {
		t.Error("都是单独关掉的，整组还拨得回来")
	}
	if !d.HasText("2 个，都是单独关掉的，要逐个打开") {
		t.Errorf("没说为什么拨不动：%q", d.Texts())
	}
	d.tier(t, "Create an issue", "直接用")
	d.tier(t, "Delete an issue for good", "先问我")
	if got := d.said(t, group); got != "各不相同" || !d.HasText("2 个，1 个先问我，1 个直接用") {
		t.Errorf("两个不一样，菜单写着「%s」：%q", got, d.Texts())
	}
	d.tidy(t)
}

// 浏览器里跑代码和传文件的那几个，整组怎么改都不动，只能一个个打开。
func TestTheBrowserKeepsTheHeavyToolsOut(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: 1600})
	d.more(t)
	alone := func(what string, want connectors.Tier) {
		t.Helper()
		at := d.tiers(t, "浏览器")
		if at["browser_evaluate"] != want || at["browser_file_upload"] != connectors.ToolOff {
			t.Errorf("%s，跑代码的是 %q，传文件的是 %q", what, at["browser_evaluate"], at["browser_file_upload"])
		}
	}
	for _, tier := range []string{"直接用", "关", "先问我"} {
		if err := d.gang(t, "能改东西的", tier); err != nil {
			t.Fatal(err)
		}
		alone("整组改成"+tier, connectors.ToolOff)
	}
	d.do(t, "逐个设置")
	d.tier(t, "在网页里跑代码", "先问我")
	if err := d.gang(t, "能改东西的", "直接用"); err != nil {
		t.Fatal(err)
	}
	alone("单独打开以后整组改成直接用", connectors.ToolAsk)
	if got := d.said(t, "能改东西的"); got != "直接用" || !d.HasText("8 个，1 个关着，1 个先问我") {
		t.Errorf("菜单写着「%s」：%q", got, d.Texts())
	}
}

// 改不成就还是原来那一档，并且说没改成。
func TestAGroupThatFailsStaysPut(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: 1400})
	d.pick(t, "待办清单")
	d.wires.stuck = true
	if err := d.gang(t, "能改东西的", "直接用"); err != nil {
		t.Fatal(err)
	}
	if got := d.said(t, "能改东西的"); got != "先问我" || !d.HasText("没改成") {
		t.Errorf("没改成，菜单写着「%s」：%q", got, d.Texts())
	}
}

// 外接的工具，看得懂的说明在上，对方起的名字在下。内置浏览器的工具都是中文名，
// 改成直接用的那几个，上面当场说它们不会先问。
func TestToolsReadLikeWords(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: 1600})
	d.pick(t, "待办清单")
	d.do(t, "逐个设置")
	if d.text(t, "Create an issue").Y > d.text(t, "create_issue").Y {
		t.Error("说明应当在名字上面")
	}
	d.pick(t, "浏览器")
	d.more(t)
	d.do(t, "逐个设置")
	for _, text := range d.Texts() {
		if strings.Contains(text, "browser_") {
			t.Errorf("界面上写着「%s」", text)
		}
	}
	if !d.HasText("看网页不问你，要在上面动手先问你") {
		t.Error("没说每次先问")
	}
	d.tier(t, "点一下", "直接用")
	if !d.HasText("「点一下」不会先问你") || d.HasText("看网页不问你，要在上面动手先问你") {
		t.Error("改成直接用，上面没说它不会先问")
	}
	d.tier(t, "打字", "直接用")
	if !d.HasText("「点一下」「打字」不会先问你") {
		t.Error("又改了一个，上面没跟着变")
	}
}

// 浏览器和操作电脑一样，页上一个开关给所有鲸鱼，单独不给哪一头在「更多」里。
func TestWhoHasTheBrowser(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: 1400})
	rack := d.world.Services().Connectors
	if !rack.Browser(fake.Release).On || !rack.Browser(fake.Main).On || d.HasText("谁能用") {
		t.Errorf("都能用时，谁能用该收着：%q", d.Texts())
	}
	d.do(t, "更多")
	d.give(t, "1.4 发版") // 拨掉
	if rack.Browser(fake.Release).On || !rack.Browser(fake.Main).On {
		t.Errorf("1.4 发版是 %+v，小鲸是 %+v", rack.Browser(fake.Release), rack.Browser(fake.Main))
	}
	if d.says("除了「1.4 发版」") == 0 {
		t.Errorf("开关底下没说少了谁：%q", d.Texts())
	}
	d.do(t, "让鲸鱼用浏览器")
	if rack.Browser(fake.Main).On || d.HasText("更多") {
		t.Errorf("关了还开着：%q", d.Texts())
	}
	d.do(t, "让鲸鱼用浏览器")
	if !rack.Browser(fake.Main).On || rack.Browser(fake.Release).On {
		t.Error("再打开，单独不给的那一头应当还是没有")
	}
	d.tidy(t)
}

// 和操作电脑一样，去掉「所有鲸鱼」是改成点名，开关不动，关了再开点过名的还在。
func TestTheBrowserForWhalesByNameStaysOn(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: 1400})
	rack := d.world.Services().Connectors
	d.do(t, "更多")
	d.give(t, "所有鲸鱼，包括以后新建的")
	if rack.Browser(fake.Main).On || d.who(t) != "还没给谁" {
		t.Errorf("去掉所有鲸鱼以后，写着「%s」", d.who(t))
	}
	d.give(t, "东京之行")
	if !rack.Browser(fake.Tokyo).On || rack.Browser(fake.Main).On || d.who(t) != "只有「东京之行」" {
		t.Errorf("点了一头以后，写着「%s」", d.who(t))
	}
	d.do(t, "让鲸鱼用浏览器")
	if rack.Browser(fake.Tokyo).On || d.HasText("更多") {
		t.Errorf("关了还开着：%q", d.Texts())
	}
	d.do(t, "让鲸鱼用浏览器")
	if !rack.Browser(fake.Tokyo).On || rack.Browser(fake.Main).On {
		t.Error("再打开，点过名的不是原来那一头")
	}
	d.tidy(t)
}

// 能改东西的工具改成直接用了，「更多」收着也写在外面。
func TestAConnectorSaysWhatWontAsk(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: 1400})
	d.pick(t, "待办清单")
	if d.HasText("不会先问你") {
		t.Errorf("都会先问，却说不问：%q", d.Texts())
	}
	if err := d.gang(t, "能改东西的", "直接用"); err != nil {
		t.Fatal(err)
	}
	d.do(t, "更多")
	if _, ok := d.starts("能改东西的"); ok || !d.HasText("「create_issue」不会先问你") {
		t.Errorf("收起「更多」，没说哪个不问：%q", d.Texts())
	}
}

// 默认的样子「更多」收着：给了所有鲸鱼，只看不改的直接用，能改东西的先问。
func TestUsualConnectorTucksItsTools(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: 1400})
	rack := d.world.Services().Connectors
	for _, err := range []error{rack.SetForWhale(1102, fake.Newborn, true), rack.SetTool(1102, "delete_issue", connectors.ToolAsk)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	d.pick(t, "账本")
	d.pick(t, "待办清单")
	if _, ok := d.starts("谁能用，"); ok {
		t.Errorf("默认的样子，谁能用还摊开着：%q", d.Texts())
	}
	if _, ok := d.starts("能改东西的"); ok {
		t.Errorf("默认的样子，工具还摊开着：%q", d.Texts())
	}
	d.more(t)
	if d.who(t) != "所有鲸鱼" || d.said(t, "能改东西的") != "先问我" || d.said(t, "只看不改的") != "直接用" {
		t.Errorf("打开「更多」是 %q", d.Texts())
	}
}

// operating 是停在操作电脑上的连接器窗口，fn 摆好它的样子。
func operating(t testing.TB, o prefsSetup, fn func(u *computer.Use)) *drawer {
	t.Helper()
	if o.world = fake.New(func() time.Time { return noon }, 0); fn != nil {
		o.world.Operate(fn)
	}
	d := connectorsIn(t, o)
	d.pick(t, "操作电脑")
	return d
}

const allow = "去允许…"

// 开一次所有鲸鱼都能用，开了才说还差哪两样。点「去允许」，给了那一行自己变成「好了」。
func TestComputerIsTurnedOnOnceForAll(t *testing.T) {
	d := operating(t, prefsSetup{still: true, h: 1000}, nil)
	sv := d.world.Services()
	if d.HasText(allow) || d.HasText("更多") {
		t.Errorf("还没打开就要授权了：%q", d.Texts())
	}
	d.do(t, "让鲸鱼操作这台电脑")
	if !d.HasText("下次说话时生效") {
		t.Errorf("换上之前没说：%q", d.Texts())
	}
	d.after()
	if u := sv.Computer.Computer(); !u.Has(fake.Main) || !u.Has(fake.Release) {
		t.Errorf("打开以后 %+v", u)
	}
	for _, name := range []string{"动手", "看屏幕"} {
		d.do(t, "去允许："+name)
		d.until(t, name+"给了", func() bool { // 点了以后的事在别的协程里做，钟拨早了就赶不上
			d.after()
			_, asks := d.AccessByRole(ui.RoleButton, "去允许："+name)
			return !asks
		})
	}
	if d.HasText(allow) || !d.HasText("好了") || d.HasText("系统会用红字") {
		t.Errorf("两样都给了，写着 %q", d.Texts())
	}
	d.do(t, "更多")
	if d.who(t) != "所有鲸鱼" {
		t.Errorf("打开了，谁能用写着「%s」", d.who(t))
	}
	d.give(t, "东京之行")
	d.after()
	if u := sv.Computer.Computer(); u.Has(fake.Tokyo) || !u.Has(fake.Main) {
		t.Errorf("在更多里关掉一头以后 %+v", u)
	}
	if d.HasText("所有鲸鱼都能用，以后新建的也能。") {
		t.Errorf("关掉了一头，还写着所有鲸鱼都能用：%q", d.Texts())
	}
	d.tidy(t)
}

// 页顶的开关管开和关，「谁能用」只管给谁。去掉「所有鲸鱼」是改成点名，开关不动，
// 菜单也还在眼前，关了再开，点过名的还是那几头。
func TestComputerForWhalesByNameStaysOn(t *testing.T) {
	d := operating(t, prefsSetup{still: true, h: 1000}, func(u *computer.Use) { u.On = true })
	sv := d.world.Services()
	d.do(t, "更多")
	d.give(t, "所有鲸鱼，包括以后新建的")
	d.after()
	if u := sv.Computer.Computer(); !u.On || u.Everyone || u.Has(fake.Main) || d.who(t) != "还没给谁" {
		t.Errorf("去掉所有鲸鱼以后 %+v，写着「%s」", u, d.who(t))
	}
	d.give(t, "东京之行")
	d.after()
	if u := sv.Computer.Computer(); !u.Has(fake.Tokyo) || u.Has(fake.Main) || d.who(t) != "只有「东京之行」" {
		t.Errorf("点了一头以后 %+v，写着「%s」", u, d.who(t))
	}
	d.do(t, "让鲸鱼操作这台电脑")
	d.after()
	if u := sv.Computer.Computer(); u.On || u.Has(fake.Tokyo) {
		t.Errorf("关了以后 %+v", u)
	}
	d.do(t, "让鲸鱼操作这台电脑")
	d.after()
	if u := sv.Computer.Computer(); !u.Has(fake.Tokyo) || u.Has(fake.Main) {
		t.Errorf("再打开 %+v", u)
	}
	d.tidy(t)
}

// 答应之前该知道的都说清，最重的排第一。开不了就说为什么，也不给开关。
func TestComputerSaysWhatItMeans(t *testing.T) {
	d := operating(t, prefsSetup{still: true, h: 1000}, nil)
	for _, want := range []string{"它能删、能发、能下单，每一步不再问你。银行这类应用别答应。", "密码、系统设置和终端，谁都不许动"} {
		if !d.HasText(want) {
			t.Errorf("没说「%s」", want)
		}
	}
	if !d.HasText("平时在后台做，不占你的鼠标和键盘") {
		t.Errorf("没说鼠标和键盘归谁用：%q", d.Texts())
	}
	if first := d.text(t, "答应一个应用，就是答应它在里面做任何事"); first.Y > d.text(t, "它看得到你的屏幕，能点、能打字").Y || first.Y > d.text(t, "头一次动每个应用之前，会在对话里问你").Y {
		t.Error("后果最重的那条应当排第一")
	}
	none := func(d *drawer, want string) {
		t.Helper()
		if _, ok := d.AccessByRole(ui.RoleSwitch, "让鲸鱼操作这台电脑"); ok || !d.HasText(want) || d.HasText(allow) {
			t.Errorf("还能开，或者没说「%s」：%q", want, d.Texts())
		}
	}
	none(operating(t, prefsSetup{still: true, h: 1000}, func(u *computer.Use) { u.Usable = false }), "暂时用不了")
	w := fake.New(func() time.Time { return noon }, 0)
	w.AgeSystem()
	old := connectorsIn(t, prefsSetup{still: true, h: 1000, world: w})
	old.pick(t, "操作电脑")
	none(old, "要 macOS 14 或更新的。")
}

// 说过「以后不问」的应用列在这一页，一个一个拿得掉。一个都没有就没有这一组。
// 开关关着也列着：再打开时它们还算数，得看得见。
func TestAppsItNoLongerAsksAboutCanBeTakenBack(t *testing.T) {
	const heading = "以后不问的应用"
	if d := operating(t, prefsSetup{still: true, h: 1000}, func(u *computer.Use) { u.On = true }); d.HasText(heading) {
		t.Errorf("一个都没答应过，还有这一组：%q", d.Texts())
	}
	for _, on := range []bool{true, false} {
		d := operating(t, prefsSetup{still: true, h: 1000}, func(u *computer.Use) {
			u.On, u.Apps = on, []computer.App{{ID: 1, Name: "备忘录"}, {ID: 2, Name: "访达"}}
		})
		sv := d.world.Services()
		if !d.HasText(heading) || !d.HasText("备忘录") || !d.HasText("访达") {
			t.Fatalf("开着 %v，没列出来：%q", on, d.Texts())
		}
		d.do(t, "移除 备忘录")
		d.after()
		if d.HasText("备忘录") || !d.HasText("访达") || len(sv.Computer.Computer().Apps) != 1 {
			t.Errorf("开着 %v，拿掉一个以后 %q", on, d.Texts())
		}
		d.do(t, "移除 访达")
		d.after()
		if d.HasText(heading) || len(sv.Computer.Computer().Apps) != 0 {
			t.Errorf("开着 %v，都拿掉了 %q", on, d.Texts())
		}
		d.tidy(t)
	}
}

// uses 是一个连接器开给了哪几头，every 是所有鲸鱼都有。
func (d *drawer) uses(t *testing.T, title string) (on []int64, every bool) {
	t.Helper()
	c := d.connector(t, title)
	for _, w := range d.world.Services().Whales.Whales() {
		for _, u := range d.world.Services().Connectors.OfWhale(w.ID) {
			if u.Connector == c.ID && u.State != connectors.Off {
				on = append(on, w.ID)
			}
		}
	}
	return on, c.Everyone
}

// 新接的连接器默认给所有鲸鱼，以后新建的也有。谁能用收在「更多」里，不用挑也建得了，
// 要少给哪一头在「更多」里改。改已有的表单里不问谁能用。
func TestANewConnectorGoesToEveryone(t *testing.T) {
	fill := func(d *drawer, name string) {
		d.write(t, "名字", name)
		d.write(t, "网址", "https://mcp.example.com")
	}
	d := connectorsIn(t, prefsSetup{still: true, h: 900})
	d.do(t, "新建连接器…")
	fill(d, "通讯录")
	if a, ok := d.AccessByRole(ui.RoleButton, "创建并连接"); !ok || a.Disabled || slices.ContainsFunc(d.AccessAll(), func(a ui.AccessInfo) bool { return strings.HasPrefix(a.Name, "谁能用，") && a.Bounds.X <= 700 }) {
		t.Errorf("新建的表单里摊着谁能用，或者建不了：%q", d.Texts())
	}
	d.Key(0, ui.KeyEnter)
	d.Advance(settle)
	if on, every := d.uses(t, "通讯录"); !every || len(on) != len(d.world.Services().Whales.Whales()) {
		t.Errorf("开给了 %v，所有鲸鱼 %v", on, every)
	}
	if !d.row(t, "通讯录").Selected {
		t.Error("建好了没停在它上面")
	}

	d.do(t, "新建连接器…")
	fill(d, "地图")
	d.more(t)
	d.give(t, "Podcast")
	if got := d.who(t); got != "所有鲸鱼，除了「Podcast」" {
		t.Errorf("写着「%s」", got)
	}
	d.do(t, "取消", "接着填")
	if got := d.who(t); got != "所有鲸鱼，除了「Podcast」" {
		t.Errorf("回来接着填，写着「%s」", got)
	}
	d.do(t, "创建并连接")
	if on, every := d.uses(t, "地图"); !every || slices.Contains(on, fake.Newborn) || !slices.Contains(on, fake.Main) {
		t.Errorf("开给了 %v，所有鲸鱼 %v", on, every)
	}
	d.do(t, "编辑…")
	if len(slices.DeleteFunc(d.AccessAll(), func(a ui.AccessInfo) bool { return !strings.HasPrefix(a.Name, "谁能用，") || a.Bounds.X > 700 })) != 0 {
		t.Errorf("改连接器的表单里也问谁能用：%q", d.Texts())
	}
	d.tidy(t)
}

// 同一个动作只有一种叫法，按钮和小窗口的标题都是。
func TestConnectorsCallTheSameThingTheSame(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: 1400})
	has := func(name string) {
		t.Helper()
		if _, ok := d.AccessByRole(ui.RoleButton, name); !ok {
			t.Errorf("没有「%s」", name)
		}
	}
	d.do(t, "新建连接器…")
	has("创建并连接")
	d.do(t, "取消")
	d.pick(t, "待办清单")
	has("删掉连接器…")
	d.do(t, "编辑…")
	has("存储并连接")
	if !d.HasText("编辑「待办清单」") {
		t.Error("小窗口的标题没写编辑的是哪一个")
	}
}

// 字放大，行首图标也放大，字和底下的说明一起往右让，不和图标挤在一起。
func TestLeadGrowsWithTheText(t *testing.T) {
	for _, size := range []float32{12, theme.SizeBody, 20} {
		d := connectorsIn(t, prefsSetup{still: true, text: ui.NewSignal(size), h: 1600})
		d.pick(t, "操作电脑")
		plain := d.text(t, "所有鲸鱼都能用，以后新建的也能。").X // 没有图标的一行
		want := plain + theme.LeadBox*size/theme.SizeBody + theme.SM
		for _, s := range []string{"答应一个应用，就是答应它在里面做任何事", "它能删、能发、能下单，每一步不再问你。银行这类应用别答应。"} {
			if x := d.text(t, s).X; x < want-0.5 || x > want+0.5 {
				t.Errorf("%v 号字，「%s」从 %v 起，该从 %v 起", size, s, x, want)
			}
		}
	}
}

// 窗口拉到最矮，填表的小窗口也装得下：按钮一直看得见，走到哪一格哪一格就滚出来。
func TestFormsFitTheShortestWindow(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: theme.LibraryShort})
	d.do(t, "新建连接器…")
	whole := func(a ui.AccessInfo) bool {
		return a.Bounds.H > 0 && abs(a.Bounds.H-a.UnclippedBounds.H) < 0.01 && a.Bounds.Y >= 0 && a.Bounds.Y+a.Bounds.H <= theme.LibraryShort
	}
	if b, ok := d.AccessByRole(ui.RoleButton, "创建并连接"); !ok || !whole(b) {
		t.Errorf("「创建并连接」在 %v，看不全", b.UnclippedBounds)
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
	to("短名")
	if a, ok := d.focused(); !ok || a.Name != "短名" || !whole(a) {
		t.Errorf("Tab 走到「%s」，它在 %v，看得见的是 %v", a.Name, a.UnclippedBounds, a.Bounds)
	}
}

// 存过的密钥界面上看不到，空着存下就是不改。
func TestStoredSecretsStayStored(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: 900})
	d.pick(t, "待办清单")
	d.do(t, "编辑…")
	if a, ok := d.AccessByRole(ui.RoleTextField, "Authorization 的内容"); !ok || a.Value != "" || a.Placeholder != "已经存着，空着就不改" {
		t.Errorf("密钥那一格是「%s」，提示是「%s」", a.Value, a.Placeholder)
	}
	got := d.wires
	d.write(t, "网址", "https://issues.example.com/v2")
	d.do(t, "存储并连接")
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
		d := connectorsIn(t, prefsSetup{still: true, h: 900})
		got := d.wires
		d.do(t, "新建连接器…")
		d.SetClipboard(text)
		d.Key(ui.Cmd, ui.KeyV)
		d.Advance(settle)
		if want.Values[0].Value != "" && slices.Contains(d.Texts(), want.Values[0].Value) {
			t.Error("粘进来的密钥原样写在界面上")
		}
		d.do(t, "创建并连接")
		if !reflect.DeepEqual(got.last, want) {
			t.Errorf("存下的是 %+v\n应当是 %+v", got.last, want)
		}
	}
	// 占位子前面照抄的字替你写上，光标就在要填的那一格。
	d := connectorsIn(t, prefsSetup{still: true, h: 900})
	d.do(t, "新建连接器…")
	d.SetClipboard("```json\n{“mcpServers”: {\"tracker\": {\"url\": \"https://tracker.example.com/mcp\", \"headers\": {\"Authorization\": \"Bearer YOUR_API_KEY\"},}}}\n```")
	d.Key(ui.Cmd, ui.KeyV)
	d.Advance(settle)
	if a, ok := d.focused(); !ok || a.Name != "Authorization 的内容" || !d.HasText("照配置填好了，看看下面对不对") {
		t.Errorf("粘完光标在「%s」", a.Name)
	}
	d.Type("tr-123")
	d.do(t, "创建并连接")
	if want := []connectors.Value{{Name: "Authorization", Value: "Bearer tr-123", Secret: true}}; !slices.Equal(d.wires.last.Values, want) {
		t.Errorf("存下的密钥是 %+v", d.wires.last.Values)
	}
	// 只给一个网址，或者一行命令，也认。认不出的说一声，字留着。
	for text, want := range map[string]connectors.Definition{
		"https://mcp.notion.com/mcp": {Title: "notion", Transport: connectors.Web, URL: "https://mcp.notion.com/mcp"},
		"npx -y @acme/notes-mcp@1.2": {Title: "notes-mcp", Transport: connectors.Program, Command: "npx", Args: []string{"-y", "@acme/notes-mcp@1.2"}},
	} {
		d := connectorsIn(t, prefsSetup{still: true, h: 900})
		d.do(t, "新建连接器…")
		d.SetClipboard(text)
		d.Key(ui.Cmd, ui.KeyV)
		d.Advance(settle)
		d.do(t, "创建并连接")
		if !reflect.DeepEqual(d.wires.last, want) {
			t.Errorf("粘了 %s，存下的是 %+v", text, d.wires.last)
		}
	}
	d = connectorsIn(t, prefsSetup{still: true, h: 900})
	d.do(t, "新建连接器…")
	d.SetClipboard("先去官网注册")
	d.Key(ui.Cmd, ui.KeyV)
	d.Advance(settle)
	if a, _ := d.AccessByRole(ui.RoleTextField, "配置"); a.Value != "先去官网注册" || !d.HasText("认不出这一段。应当是带花括号的一整段，或者一个网址、一行命令") {
		t.Errorf("粘了不认得的，大框里是「%s」", a.Value)
	}
	d.do(t, "取消")

	d = connectorsIn(t, prefsSetup{still: true, h: 900})
	d.do(t, "新建连接器…")
	d.SetClipboard(`{"mcpServers":{"a":{"command":"a"},"b":{"command":"b"}}}`)
	d.Key(ui.Cmd, ui.KeyV)
	d.Advance(settle)
	if !d.HasText("这段配置里不止一个连接器，一次粘一个") {
		t.Error("一次粘了两个，没说")
	}
}

// 命令照原样来回：引号里的空格、引号、反斜杠都不丢。
func TestCommandsSurviveTheForm(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: 900})
	got := d.wires
	for line, want := range map[string][]string{
		`npx -y a`: {"npx", "-y", "a"}, `run "a b" 'c d' e\ f`: {"run", "a b", "c d", "e f"}, `run "" x`: {"run", "", "x"},
		`run 'it'\''s' "say \"hi\""`: {"run", "it's", `say "hi"`}, `run 'C:\dir'`: {"run", `C:\dir`},
	} {
		d.do(t, "新建连接器…", "这台电脑上的程序")
		d.write(t, "名字", "试")
		d.write(t, "命令", line)
		d.do(t, "创建并连接")
		if all := append([]string{got.last.Command}, got.last.Args...); !slices.Equal(all, want) {
			t.Errorf("%s 拆成了 %q", line, all)
		}
		d.do(t, "编辑…") // 再打开，拼回来的那一行存下去还是一样
		d.write(t, "名字", "再试")
		d.do(t, "存储并连接")
		if all := append([]string{got.last.Command}, got.last.Args...); !slices.Equal(all, want) {
			t.Errorf("%s 来回一趟成了 %q", line, all)
		}
	}
}

// 改不成的时候，那一档要弹回来，不能看着像改成了。
func TestATierThatFailsGoesBack(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: 1400})
	d.pick(t, "待办清单")
	d.do(t, "逐个设置")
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
	d := connectorsIn(t, prefsSetup{still: true, h: 1400})
	d.pick(t, "账本")
	d.do(t, "删掉连接器…")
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
	d := connectorsIn(t, prefsSetup{still: true, world: w})
	d.do(t, "去下载")
	if got := d.OpenedURLs(); len(got) != 1 || got[0] != "https://www.google.com/chrome/" {
		t.Errorf("打开了 %v", got)
	}
	d.do(t, "再试一次")
	d.until(t, "正在试", func() bool { return d.connector(t, "浏览器").Trial == connectors.Trying })
	d.after()
	if d.HasText("这台电脑没装 Google Chrome 或 Microsoft Edge") {
		t.Error("试成了还说没装")
	}
}

// 旧的登录搬不过来，要说出来，它们留到你说移走为止。
func TestOldSignInsAreToldOf(t *testing.T) {
	w := fake.New(func() time.Time { return noon }, 0)
	w.LeaveLogins(true)
	d := connectorsIn(t, prefsSetup{still: true, world: w})
	d.pick(t, "浏览器")
	if !d.HasText("要用的网站得再登录一次") {
		t.Fatalf("没说：%q", d.Texts())
	}
	d.do(t, "移到废纸篓")
	d.after()
	if d.HasText("要用的网站得再登录一次") || w.Services().Connectors.OldLogins() {
		t.Error("移走了还在说")
	}
}

// TestTourComputer 把操作电脑那一页的每种样子都拍一张，给人看，不比对。
func TestTourComputer(t *testing.T) {
	if shots() == "" {
		t.Skip("要看图才跑")
	}
	granted := func(control, screen computer.Grant) func(u *computer.Use) {
		return func(u *computer.Use) { u.On, u.Control, u.Screen = true, control, screen }
	}
	for _, dark := range []bool{false, true} {
		tag := map[bool]string{false: "-light", true: "-dark"}[dark]
		take := func(name string, fn func(u *computer.Use)) *drawer {
			d := operating(t, prefsSetup{dark: dark, h: 820}, fn)
			d.SetSystemMenus(false)
			d.shoot(t, "computer-"+name+tag)
			return d
		}
		take("off", nil)
		take("pending", func(u *computer.Use) { granted(computer.None, computer.None)(u); u.Pending = true })
		take("looking", granted(computer.Looking, computer.Looking))
		take("none", granted(computer.None, computer.None))
		take("some", granted(computer.Some, computer.None))
		take("unknown", granted(computer.Unknown, computer.Unknown))
		take("none-before-27.3", func(u *computer.Use) { granted(computer.None, computer.All)(u); u.System = "26.4" })
		d := take("all", granted(computer.All, computer.All))
		d.do(t, "更多")
		d.shoot(t, "computer-all-more"+tag)
		take("apps", func(u *computer.Use) {
			granted(computer.All, computer.All)(u)
			u.Apps = []computer.App{{ID: 1, Name: "Numbers 表格"}, {ID: 2, Name: "备忘录"}, {ID: 3, Name: "访达"}}
		})
		take("unusable", func(u *computer.Use) { u.Usable = false })
		w := fake.New(func() time.Time { return noon }, 0)
		w.AgeSystem()
		d = connectorsIn(t, prefsSetup{dark: dark, h: 820, world: w})
		d.pick(t, "操作电脑")
		d.shoot(t, "computer-old"+tag)
	}
}

// TestTourConnectors 把连接器窗口的每种样子都拍一张，给人看，不比对。
func TestTourConnectors(t *testing.T) {
	if shots() == "" {
		t.Skip("要看图才跑")
	}
	for _, dark := range []bool{false, true} {
		tag := map[bool]string{false: "-light", true: "-dark"}[dark]
		at := func(pick string, h float32, change func(w *fake.World)) *drawer {
			w := fake.New(func() time.Time { return noon }, 0)
			if change != nil {
				change(w)
			}
			d := connectorsIn(t, prefsSetup{dark: dark, h: h, world: w})
			d.SetSystemMenus(false)
			if pick != "" {
				d.pick(t, pick)
			}
			return d
		}
		at("", 0, (*fake.World).Bare).shoot(t, "connectors-empty"+tag)
		at("浏览器", 900, nil).shoot(t, "browser"+tag)
		at("浏览器", 0, (*fake.World).LoseChrome).shoot(t, "browser-nochrome"+tag)
		at("浏览器", 900, func(w *fake.World) { w.LeaveLogins(true) }).shoot(t, "browser-old"+tag)
		d := at("待办清单", 800, nil)
		d.shoot(t, "connector-partly"+tag)
		d.do(t, "再试一次")
		d.after()
		d.shoot(t, "connector"+tag)
		d.do(t, "谁能用，"+d.who(t))
		d.shoot(t, "connector-who"+tag)
		d.Key(0, ui.KeyEscape)
		d.Advance(time.Second)
		d.do(t, "能改东西的，"+d.said(t, "能改东西的"))
		d.shoot(t, "connector-group"+tag)
		d.Key(0, ui.KeyEscape)
		d.Advance(time.Second)
		d.do(t, "逐个设置")
		d.shoot(t, "connector-each"+tag)
		d = at("账本", 0, nil)
		d.do(t, "看原话")
		d.shoot(t, "connector-broken"+tag)
		d.do(t, "删掉连接器…")
		d.shoot(t, "connector-delete"+tag)
		at("笔记", 0, nil).shoot(t, "connector-trying"+tag)
		d = at("待办清单", 0, nil)
		d.do(t, "编辑…")
		d.shoot(t, "connector-edit"+tag)
		d = at("", 0, nil)
		d.do(t, "新建连接器…")
		d.shoot(t, "connector-new"+tag)
		d.SetClipboard(`{"mcpServers":{"calendar":{"command":"npx","args":["-y","calendar-mcp","--dir","/Users/you/日历 归档"],"env":{"CALENDAR_TOKEN":"<your token>","LANG":"zh"}}}}`)
		d.Key(ui.Cmd, ui.KeyV)
		d.Advance(time.Second)
		d.shoot(t, "connector-pasted"+tag)
		d = at("", 700, nil)
		d.plugs.Show(connectors.At{New: true})
		d.Advance(time.Second)
		d.more(t)
		d.shoot(t, "connector-new-more"+tag)
	}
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
