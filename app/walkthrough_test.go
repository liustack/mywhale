package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
	"github.com/liustack/mywhale/update"
)

// says 数看得见的几处写着 s。
func (d *desk) says(s string) (n int) {
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleText && a.Bounds.H > 0 && strings.Contains(a.Name, s) {
			n++
		}
	}
	return n
}

// 连接器本身是好的，只在几头鲸鱼那里断了：不同时说「连得上」和「连不上」，只说坏的那句，鲸鱼的名字在前。
func TestAConnectorDoesNotSayBothThings(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: 1400})
	d.pick(t, "待办清单")
	if !d.HasText("1.4 发版连不上") || d.says("连得上") != 0 {
		t.Errorf("写着 %q", d.Texts())
	}
	if len(d.desk.named(ui.RoleButton, "再试一次")) != 1 {
		t.Error("应当有一颗「再试一次」")
	}
}

// 浏览器那一页，开关在说明前面，一件事只有一句，谁能用和它的工具收在「更多」里。装过了就不再说第一次要下载。
func TestTheBrowserPageGetsToThePoint(t *testing.T) {
	d := connectorsIn(t, prefsSetup{still: true, h: 1600})
	who := d.switched(t, "让鲸鱼用浏览器")
	facts, _ := d.AccessByRole(ui.RoleHeading, "开了以后")
	if facts.Bounds.Y < who.Bounds.Y {
		t.Errorf("开关在 %v，说明在 %v", who.Bounds.Y, facts.Bounds.Y)
	}
	if _, ok := d.AccessByRole(ui.RoleHeading, "它的工具"); ok {
		t.Errorf("工具没收进「更多」：%q", d.Texts())
	}
	if d.says("第一次用") != 0 {
		t.Error("已经在用了，还说第一次要下载")
	}
	facing := 0
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleText && a.Bounds.Y > facts.Bounds.Y+facts.Bounds.H && a.Bounds.X > theme.LibrarySide {
			facing++
		}
	}
	if facing != 3 {
		t.Errorf("「开了以后」底下有 %d 句，应当是三件事各一句", facing)
	}
	w := fake.New(func() time.Time { return noon }, 0)
	w.Bare()
	if d = connectorsIn(t, prefsSetup{still: true, h: 1600, world: w}); d.says("第一次用") != 0 || d.says("Node.js") != 0 {
		t.Errorf("还没用过，什么都不用先装，也不用等下载：%q", d.Texts())
	}
}

// 自动化出过事的那一行只说为什么停了，下一次什么时候在底下那行。标题放得下就写全。
func TestARoutinePageSaysTheTimeOnce(t *testing.T) {
	d := open(t, setup{h: 1600, w: theme.WindowWidth, still: true, saved: app.Saved{Whale: fake.Builds}})
	d.tap(t, "Dependency Digest")
	next := 0
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleText && a.Bounds.H > 0 && a.Name == "周一 08:30" {
			next++
		}
	}
	if !d.HasText("上次到上限停了") || next != 1 {
		t.Errorf("右栏里是 %q", d.Texts())
	}
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleHeading && strings.HasPrefix(a.Name, "Dependency Digest") && a.Bounds.H < 30 {
			t.Errorf("标题只有一行，断在中间：%v", a.Bounds)
		}
	}
	d = calm(t, setup{h: 1600, w: theme.WindowWidth}, fake.Main)
	d.tap(t, "写日报")
	if d.says("错过了") == 0 || d.says("电脑睡着") != 0 {
		t.Error("看的时候和改的时候，这一格应当叫一个名字")
	}
}

// 没做完的支线，对话里那一行不说做完了：在做的写在做，等你批准的写等你批准。
func TestUnfinishedWorkIsNotOver(t *testing.T) {
	d := calm(t, setup{h: 1600, w: theme.WindowWidth}, fake.Tokyo)
	if len(d.named(ui.RoleButton, survey+"，在做")) == 0 {
		t.Errorf("还在做的那件，写着 %q", d.Texts())
	}
	d = open(t, setup{h: 1600, still: true, saved: app.Saved{Whale: fake.Builds}}) // 停在那里等你批准，也还没完
	if len(d.named(ui.RoleButton, "整理上周失败的构建，航海图，等你批准")) == 0 || slices.ContainsFunc(d.Texts(), func(s string) bool { return strings.Contains(s, "整理上周失败的构建，航海图，做完") }) {
		t.Errorf("等你批准的那件，写着 %q", d.Texts())
	}
}

// 在对话里找用的是全应用那一种搜索框，聚焦时那条边变成强调色，宽 FieldFocusWidth，不画系统那圈 3 宽的。
func TestTheFindFieldHasTheSameEdge(t *testing.T) {
	d := calm(t, setup{still: true}, fake.Main)
	d.press(ui.Cmd, ui.KeyF)
	d.Advance(time.Second)
	f, ok := d.starts("在对话里找")
	for _, a := range d.AccessAll() {
		if a.Focused {
			f, ok = a, true
		}
	}
	if !ok {
		t.Fatal("没有搜索框")
	}
	img := d.Image()
	x := int((f.Bounds.X + f.Bounds.W/2) * 2)
	if c := img.RGBAAt(x, int(f.Bounds.Y*2)); int(c.B) < int(c.R)+20 {
		t.Errorf("聚焦了，边没有变成强调色，是 %v", c)
	}
	// 边宽 FieldFocusWidth：框外贴着的那一点也是强调色，再往外就不是了（不画系统那圈 3 宽的）。
	if c := img.RGBAAt(x, int((f.Bounds.Y-theme.FieldFocusWidth+theme.Line)*2)); int(c.B) < int(c.R)+20 {
		t.Errorf("聚焦了，边只有一点宽，框外贴着的是 %v", c)
	}
	if c := img.RGBAAt(x, int((f.Bounds.Y-theme.FieldFocusWidth)*2)-1); int(c.B) >= int(c.R)+20 {
		t.Errorf("聚焦了，边比 %v 还宽，外面是 %v", theme.FieldFocusWidth, c)
	}
}

// 编辑鲸鱼的窗口和别的表单一个样子：格名在左，要填的在右。
func TestTheEditWindowIsAForm(t *testing.T) {
	d := calm(t, setup{}, fake.Tokyo)
	d.command(t, "rename")
	d.Advance(time.Second)
	for _, name := range []string{"代号", "目标"} {
		field, ok := d.AccessByRole(ui.RoleTextField, name)
		if !ok {
			t.Fatalf("没有「%s」这一格", name)
		}
		found := false
		for _, a := range d.AccessAll() {
			if a.Role == ui.RoleText && a.Name == name && a.Bounds.X+a.Bounds.W < field.Bounds.X && a.Bounds.Y >= field.Bounds.Y && a.Bounds.Y < field.Bounds.Y+theme.HeightRegular {
				found = true
			}
		}
		if !found {
			t.Errorf("「%s」不在那一格的左边", name)
		}
	}
}

// 在等谁只说一遍：小窗口开着在小窗口上，收起来了在右上角那一颗上，不再另开提示条。
func TestWaitingToRestartIsSaidOnce(t *testing.T) {
	u := &updater{}
	u.set(waits)
	d := updating(t, u, updates.News{})
	u.set(func(s *update.Status) { s.Phase, s.WaitingFor = update.Waiting, "每月对账正在回话" })
	d.Advance(time.Second)
	if n := d.says("每月对账正在回话"); n != 0 || d.toasts() != 0 {
		t.Errorf("小窗口收着，应当只有右上角那一颗，又说了 %d 遍", n)
	}
	pill := "每月对账正在回话，完了就重启"
	d.ClickAt(d.named(ui.RoleButton, pill)[0])
	d.Advance(time.Second)
	if n := d.says("每月对账正在回话"); n != 1 {
		t.Errorf("点开以后，说了 %d 遍", n)
	}
	d.Advance(time.Minute)
	if d.says("每月对账正在回话") != 1 {
		t.Error("还在等，自己收走了")
	}
	d.click(t, "取消重启")
	d.until(t, "反悔", func() bool { return u.did("cancel") })
	u.set(waits)
	d.Advance(time.Second)
	if d.says("每月对账正在回话") != 0 {
		t.Error("不等了，还在说")
	}
}

// 鲸鱼还没给自己起名字，拿来顶替的是你那句话的开头，写进「跟谁说」里读不通。
func TestANamelessWhaleIsNotAddressed(t *testing.T) {
	d := calm(t, setup{}, fake.Main)
	d.press(ui.Cmd, ui.KeyN)
	d.Type("想学会做天然酵种面包")
	d.press(0, ui.KeyEnter)
	if d.holds() != "接着说" {
		t.Errorf("还没起名，输入框写着 %q", d.holds())
	}
	all := d.pod()
	id := all[len(all)-1].ID
	d.world.TakeOn(id, "学做面包", "教会我做天然酵种面包")
	d.Advance(time.Second)
	if d.holds() != "跟学做面包说" {
		t.Errorf("起好名了，输入框写着 %q", d.holds())
	}
}

// 提示条出来的时候，对话往上让，不压住正在做的那一行。
func TestAToastDoesNotCoverTheTalk(t *testing.T) {
	d := open(t, setup{still: true, saved: app.Saved{Whale: fake.Main}})
	bottom := func() float32 {
		low := float32(0)
		for _, a := range d.AccessAll() {
			if strings.Contains(a.Name, "正在核对") && a.Bounds.X > theme.SidebarWidth && a.Bounds.X < theme.WindowWidth-theme.InspectorWidth && a.Bounds.Y > theme.BarHeight {
				low = max(low, a.Bounds.Y+a.Bounds.H)
			}
		}
		return low
	}
	if bottom() == 0 {
		t.Fatalf("没有正在做的那一行：%q", d.Texts())
	}
	d.tap(t, "记忆")
	d.click(t, locales.MemoryMoreOf("周报用中文写，不超过一屏"))
	if err := d.ChooseMenuItem(locales.MemoryForget()); err != nil {
		t.Fatal(err)
	}
	d.Advance(600 * time.Millisecond)
	bar := float32(0)
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "撤销" && a.Bounds.X < theme.WindowWidth-theme.InspectorWidth {
			bar = a.Bounds.Y - theme.SM
		}
	}
	if bar == 0 || bottom() > bar {
		t.Errorf("那一行的底在 %v，提示条的顶在 %v", bottom(), bar)
	}
}

// 窗口最窄、字最大，胶囊里写不下要批准什么，就只说在等批准，不停在冒号后面。写得下几个字的照旧说是哪件。
func TestTheCapsuleNeverStopsAtTheColon(t *testing.T) {
	largest := theme.TextSizes[len(theme.TextSizes)-1]
	for _, c := range []struct {
		lang string
		wide float32
		size float32
		want string
	}{
		{"en", theme.WindowMinWidth, largest, "Needs approval"},
		{"en", theme.WindowWidth, 0, "Waiting for approval: 删掉 旧版公告.md，改 2 个文件"},
		{"zh-CN", theme.WindowMinWidth, largest, "等你批准：删掉 旧版公告.md，改 2 个文件"},
	} {
		d := open(t, setup{lang: c.lang, w: c.wide, h: theme.WindowMinHeight, still: true, saved: app.Saved{Whale: fake.Release, TextSize: c.size}})
		all := d.Texts()
		at := slices.Index(all, "info.circle")                 // 右上角开关右栏的那颗排在胶囊前面
		if at < 0 || at+4 >= len(all) || all[at+4] != c.want { // 胶囊、头像、名字，然后是在做什么
			t.Errorf("%s，窗口 %v 宽，胶囊里是 %q", c.lang, c.wide, all)
		}
	}
}

// 填表的小窗口里，左边那一列的格名每种语言都放得下，不截断。
func TestFormLabelsFitInEveryLanguage(t *testing.T) {
	right := (theme.LibraryWidth-theme.EditorWidth)/2 + theme.LG + theme.FormLabel // 格名靠右，都停在这条线上
	for _, lang := range []string{"en", "zh-CN"} {
		world := fake.New(func() time.Time { return noon }, 0)
		v := app.NewConnectorsWindow(world.Services(), ui.NewSignal[float32](theme.SizeBody))
		v.Show(connectors.At{New: true})
		d := &drawer{desk: desk{world: world}, plugs: v}
		d.mount(t, prefsSetup{lang: lang, still: true}, v.View, theme.LibraryWidth, 1200)
		n := 0
		for _, a := range d.AccessAll() {
			if a.Role != ui.RoleText || abs(a.Bounds.X+a.Bounds.W-right) > 1 || a.Bounds.H == 0 {
				continue
			}
			n++
			if w := bodyWidth(a.Name); w > theme.FormLabel {
				t.Errorf("%s：「%s」要 %v 宽，那一列只有 %v", lang, a.Name, w, theme.FormLabel)
			}
		}
		if n < 4 {
			t.Errorf("%s：只量到 %d 个格名", lang, n)
		}
	}
}

// 编辑鲸鱼的小窗口里，左边那一列的格名每种语言都放得下，不截断。
func TestWhaleFormLabelsFitInEveryLanguage(t *testing.T) {
	for _, tag := range apptest.Languages {
		apptest.In(t, tag)
		ui.NewTester(func() {}, 1, 1).Close() // 上一个画面定过的语言还记着，清掉
		for _, say := range []func() string{locales.CommonFieldName, locales.WhaleFieldCodename, locales.WhaleJob, locales.GoalCountsField} {
			if w := bodyWidth(say()); w == 0 || w > theme.FormLabel {
				t.Errorf("%s：「%s」要 %v 宽，那一列只有 %v", tag, say(), w, theme.FormLabel)
			}
		}
	}
}

// 画廊的简介左边那一列名字每种语言都放得下，不截断。自动化的一页同样的一列在 routines 里量。
func TestInfoNamesFitInEveryLanguage(t *testing.T) {
	for _, tag := range apptest.Languages {
		apptest.In(t, tag)
		ui.NewTester(func() {}, 1, 1).Close() // 上一个画面定过的语言还记着，清掉
		for _, say := range []func() string{locales.GalleryName, locales.GalleryInfoKind, locales.GallerySize, locales.GalleryInfoPages, locales.GalleryInfoPixels, locales.GalleryInfoLength, locales.GalleryModified} {
			if w := widthOf(say(), theme.Note); w == 0 || w > theme.InfoLabel {
				t.Errorf("%s：「%s」要 %v 宽，那一列只有 %v", tag, say(), w, theme.InfoLabel)
			}
		}
	}
}

// bodyWidth 是一句正文不截断要多宽。
func bodyWidth(text string) float32 { return widthOf(text, theme.Body) }

// widthOf 是一句话用 look 写，不截断要多宽。
func widthOf(text string, look s.Attr) float32 {
	tt := ui.NewTester(func() {
		theme.Apply(ui.Current())
		ui.Row().Children(func() { ui.Text(text).Style(look, theme.OneLine) })
	}, 900, 60)
	defer tt.Close()
	r, _ := tt.Find(text)
	return r.W
}
