package app_test

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/gallery"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/theme"
)

// TestMenuShowsWhalesByTheirFaces 守着菜单里的图标：命令用符号，鲸鱼用它自己的头像，
// 没有的那几头不占位置。
func TestMenuShowsWhalesByTheirFaces(t *testing.T) {
	world := fake.New(func() time.Time { return noon }, 0)
	win := app.NewWindow(world.Services(), app.Saved{})
	menu := win.Menu(func(do func()) { do() })
	d := ui.NewTesterWith(win.View, theme.WindowWidth, theme.WindowHeight, ui.TesterOptions{Now: noon})
	defer d.Close()
	d.Advance(time.Second)

	for _, id := range []string{"settings", "new", "rename", "delete", "approve", "deny", "jump", "inbox"} {
		if it := menu.ItemByID(id); it.Icon == nil {
			t.Errorf("「%s」没有图标", it.Label)
		}
	}
	first, second, eighth := menu.ItemByID("whale-1"), menu.ItemByID("whale-2"), menu.ItemByID("whale-8")
	if first.Icon == nil || first.Icon == second.Icon {
		t.Errorf("%s 和 %s 应当各有各的头像", first.Label, second.Label)
	}
	if first.Hidden || !eighth.Hidden {
		t.Errorf("一共七头，第一头 hidden=%v，第八头 hidden=%v", first.Hidden, eighth.Hidden)
	}
}

// 换语言时菜单不重做，字当场换，鲸鱼的名字不动。
func TestMenuFollowsTheLanguage(t *testing.T) {
	world := fake.New(func() time.Time { return noon }, 0)
	win := app.NewWindow(world.Services(), app.Saved{})
	menu := win.Menu(func(do func()) { do() })
	d := ui.NewTesterWith(win.View, theme.WindowWidth, theme.WindowHeight, ui.TesterOptions{Now: noon})
	defer d.Close()
	name := world.Services().Whales.Whales()[0].Name
	for _, c := range []struct{ tag, bar, settings, left string }{
		{"zh-Hans", "鲸鱼", "设置…", "隐藏左栏"},
		{"en", "Whale", "Settings…", "Hide Sidebar"},
	} {
		d.SetLocale(c.tag)
		d.Advance(time.Second)
		got := []string{menu.Items()[1].Label, menu.ItemByID("settings").Label, menu.ItemByID("left").Label, menu.ItemByID("whale-1").Label}
		if want := []string{c.bar, c.settings, c.left, name}; !slices.Equal(got, want) {
			t.Errorf("%s 的菜单是 %q，应当是 %q", c.tag, got, want)
		}
	}
}

// 系统的菜单比窗口先拿到按键，不带 ⌘、⌥ 的键写进去，正打着字的框和网页就收不到它。
func TestTheMenuTakesNoBareKeys(t *testing.T) {
	win := app.NewWindow(fake.New(func() time.Time { return noon }, 0).Services(), app.Saved{})
	win.UseGallery(gallery.Options{Kinds: blankKind})
	menu := win.Menu(func(do func()) { do() })
	seen := 0
	for _, g := range win.Commands() {
		for _, c := range g.Commands {
			if c.Key.IsZero() {
				continue
			}
			seen++
			if got, bare := menu.ItemByID(c.ID).Accelerator, c.Key.Mods == 0; bare != (got == "") {
				t.Errorf("%s 的键是 %s，菜单里写的是 %q", c.ID, c.Key, got)
			}
		}
	}
	if seen == 0 {
		t.Fatal("一个带键的命令都没有")
	}
}

// 技能和连接器在「窗口」菜单里，各开各的窗口。它们只是开个窗口，名字后面没有省略号。
func TestTheWindowMenuOpensTheLibraries(t *testing.T) {
	win := app.NewWindow(fake.New(func() time.Time { return noon }, 0).Services(), app.Saved{})
	var opened []string
	win.Skills = func(skills.At) { opened = append(opened, "技能") }
	win.Connectors = func(connectors.At) { opened = append(opened, "连接器") }
	menu := win.Menu(func(do func()) { do() })
	d := ui.NewTesterWith(win.View, theme.WindowWidth, theme.WindowHeight, ui.TesterOptions{Now: noon})
	defer d.Close()
	d.SetLocale("zh-CN")
	d.Advance(time.Second)
	bar := menu.Items()
	window := bar[slices.IndexFunc(bar, func(it *mygo.MenuItem) bool { return it.Role == mygo.RoleWindowMenu })]
	var names []string
	for _, it := range window.Submenu {
		if it.ID != "" {
			names = append(names, it.Label)
			it.Click(it, nil)
		}
	}
	if want := []string{"技能", "连接器"}; !slices.Equal(names, want) || !slices.Equal(opened, want) {
		t.Errorf("「窗口」菜单里是 %q，打开的是 %q", names, opened)
	}
}

// 菜单的每一项都跟着会变的值走：读不到会变的值的，一次定死，不留一个永远不再跑的跟随。
func TestMenuFollowsOnlyWhatChanges(t *testing.T) {
	world := fake.New(func() time.Time { return noon }, 0)
	win := app.NewWindow(world.Services(), app.Saved{})
	win.UseGallery(gallery.Options{Kinds: blankKind})
	win.Menu(func(do func()) { do() })
	d := ui.NewTesterWith(win.View, theme.WindowWidth, theme.WindowHeight, ui.TesterOptions{Now: noon})
	defer d.Close()
	d.Advance(time.Second)
	for _, at := range d.StaticEffects() {
		if strings.Contains(at, "mywhale") {
			t.Errorf("菜单里有一项跟着不会变的值：%s", at)
		}
	}
}

// 致谢在「帮助」菜单里，苹果自己的应用也放在这。没打包的应用里没有那份文件，这一项是灰的。
func TestTheHelpMenuOpensTheCredits(t *testing.T) {
	for _, packed := range []bool{false, true} {
		win := app.NewWindow(fake.New(func() time.Time { return noon }, 0).Services(), app.Saved{})
		opened := 0
		if packed {
			win.Credits = func() error { opened++; return errors.New("没有能打开它的应用") }
		}
		var in *ui.Context
		menu := win.Menu(func(do func()) { in.Post(do) })
		d := ui.NewTesterWith(func() { in = ui.Current(); win.View() }, theme.WindowWidth, theme.WindowHeight, ui.TesterOptions{Now: noon})
		defer d.Close()
		d.SetLocale("zh-CN")
		d.Advance(time.Second)
		bar := menu.Items()
		help := bar[len(bar)-1]
		if help.Role != mygo.RoleHelp || len(help.Submenu) != 1 || help.Submenu[0].Label != "致谢" || help.Submenu[0].Disabled == packed {
			t.Fatalf("打包了 %v，「帮助」菜单是 %+v", packed, help.Submenu)
		}
		if packed {
			help.Submenu[0].Click(help.Submenu[0], nil)
			d.Advance(time.Second)
			if opened != 1 || !d.HasText("没有能打开它的应用") {
				t.Errorf("打开了 %d 次，没打开时说的是 %q", opened, d.Texts())
			}
		}
	}
}

// 没有画廊的窗口，网页开着时菜单栏上才有「预览」，里面是网页头上那几样，没有翻文件的。
func TestMenuOfAWebPage(t *testing.T) {
	v := atLantern(t, setup{}, nil)
	menu := v.win.Menu(func(do func()) { do() })
	v.SetLocale("en")
	v.SetLocale("zh-CN")
	v.Advance(time.Second)
	preview := func() *mygo.MenuItem {
		for _, it := range menu.Items() {
			if it.Label == "预览" {
				return it
			}
		}
		t.Fatal("菜单栏上没有「预览」")
		return nil
	}
	if !preview().Hidden {
		t.Error("没开网页，菜单栏上却露着「预览」")
	}
	v.press1(t)
	v.draws(t)
	if preview().Hidden {
		t.Error("网页开着，菜单栏上没露出「预览」")
	}
	got := map[string]bool{}
	for _, it := range preview().Submenu {
		got[it.Label] = !it.Disabled && !it.Hidden
	}
	for _, name := range []string{"重新载入", "看源码", "铺满窗口", "关闭预览"} {
		if !got[name] {
			t.Errorf("「%s」用不了，菜单里是 %v", name, got)
		}
	}
	if _, ok := got["下一个文件"]; ok {
		t.Error("没有画廊，菜单里却能翻文件")
	}
}

// 小面板有键盘时，主窗口的菜单把快捷键全让开：在那里按 Cmd+回车、Cmd+Delete，不能定了主窗口里那件事。
// 编辑的那几样和关窗口认的是眼前的窗口，留着。收起来以后一样不少地回来。
func TestTheMenuGivesUpItsKeysToTheQuickPanel(t *testing.T) {
	win := app.NewWindow(fake.New(func() time.Time { return noon }, 0).Services(), app.Saved{Whale: fake.Release})
	win.UseGallery(gallery.Options{Kinds: blankKind})
	menu := win.Menu(func(do func()) { do() })
	d := ui.NewTesterWith(win.View, theme.WindowWidth, theme.WindowHeight, ui.TesterOptions{Now: noon})
	defer d.Close()
	d.Advance(time.Second)
	keys := func() map[string]string {
		out := map[string]string{}
		var walk func([]*mygo.MenuItem)
		walk = func(all []*mygo.MenuItem) {
			for _, it := range all {
				if it.Accelerator != "" {
					out[cmp.Or(it.ID, string(it.Role))] = it.Accelerator
				}
				walk(it.Submenu)
			}
		}
		walk(menu.Items())
		return out
	}
	before := keys()
	if before["approve"] == "" || before["deny"] == "" || before[string(mygo.RoleQuit)] == "" {
		t.Fatalf("菜单里本来的键：%v", before)
	}
	win.Hush(true)
	win.Hush(true) // 叫两遍也一样
	d.Advance(time.Second)
	for id := range keys() {
		if !slices.Contains([]string{"undo", "redo", "cut", "copy", "paste", "pasteAndMatchStyle", "selectAll", "close"}, id) {
			t.Errorf("「%s」还占着键", id)
		}
	}
	win.Hush(false)
	if after := keys(); !maps.Equal(before, after) {
		t.Errorf("收回来以后是 %v，原来是 %v", after, before)
	}
}

// 批准、拒绝这会儿做不了，菜单就不占着它们的键：系统的菜单比窗口先拿到按键，置灰也一样。
// 占着的话，在表单里按 Cmd+Return 存不了，在别的窗口里写字按 Cmd+Delete 会拒绝主窗口里那件事。
func TestTheMenuKeepsTheDecidingKeysOnlyWhileTheyDecide(t *testing.T) {
	none := func(*testing.T, *desk) {}
	for name, c := range map[string]struct {
		whale     int64
		do        func(t *testing.T, d *desk)
		yes, deny bool // 「批准」「拒绝」该不该占着键
	}{
		"眼前有一件":    {fake.Release, none, true, true},
		"眼前那件收不回来": {fake.Builds, none, false, true},
		"没有要定的":    {fake.Newborn, none, false, false},
		"开着表单":     {fake.Release, func(t *testing.T, d *desk) { d.command(t, "rename") }, false, false},
		"表单开过又关上":  {fake.Release, func(t *testing.T, d *desk) { d.command(t, "rename"); d.press(0, ui.KeyEscape) }, true, true},
		"输入框里有字":   {fake.Release, func(_ *testing.T, d *desk) { d.Type("等等") }, false, false},
		"键盘在别的窗口":  {fake.Release, func(_ *testing.T, d *desk) { d.SetWindowActive(false) }, false, false},
		"小面板来过又走了": {fake.Release, func(_ *testing.T, d *desk) { d.win.Hush(true); d.Type("等等"); d.win.Hush(false) }, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			var menu *mygo.Menu
			d := openWith(t, setup{saved: app.Saved{Whale: c.whale}}, func(w *app.Window) { menu = w.Menu(func(do func()) { do() }) })
			c.do(t, d)
			d.Advance(time.Second)
			for id, keeps := range map[string]bool{"approve": c.yes, "deny": c.deny} {
				if it := menu.ItemByID(id); (it.Accelerator != "") != keeps || it.Disabled == keeps {
					t.Errorf("%s 的键是 %q，置灰 %v，应当做得了是 %v", id, it.Accelerator, it.Disabled, keeps)
				}
			}
		})
	}
}

// 菜单里只写动作，不写是哪一个：右键点在哪一行、菜单栏停在哪头鲸鱼，已经说清了。
// 是哪一个只在「真的要删吗」那一问的标题里说。删除照系统自带应用的叫法。
func TestMenusSayTheActionNotTheThing(t *testing.T) {
	for _, c := range []struct{ lang, edit, del, title string }{
		{"zh-Hans", "编辑…", "删除…", "删除「%s」？"},
		{"en", "Edit…", "Delete…", "Delete “%s”?"},
	} {
		t.Run(c.lang, func(t *testing.T) {
			apptest.In(t, c.lang)
			d := open(t, setup{lang: c.lang, still: true, saved: app.Saved{Whale: fake.Builds}})
			whale := d.whale(fake.Builds).Name
			chore := d.world.Services().Routines.Routines(fake.Builds)[0].Title
			for _, row := range []string{whale, chore} {
				if err := d.RightClick(row); err != nil {
					t.Fatal(err)
				}
				got := d.Menu()
				d.CloseMenu()
				if !slices.Contains(got, c.edit) || !slices.Contains(got, c.del) {
					t.Errorf("「%s」的右键菜单是 %q，要有 %s 和 %s", row, got, c.edit, c.del)
				}
				for _, item := range got {
					if strings.Contains(item, row) {
						t.Errorf("「%s」的右键菜单里写着它的名字：%s", row, item)
					}
				}
			}
			for id, want := range map[string]string{"rename": c.edit, "delete": c.del} {
				for _, g := range d.win.Commands() {
					for _, cmd := range g.Commands {
						if cmd.ID == id && cmd.Title() != want {
							t.Errorf("菜单栏里的 %s 写成 %q，应当是 %q", id, cmd.Title(), want)
						}
					}
				}
			}
			d.command(t, "delete")
			d.Advance(time.Second)
			if title := fmt.Sprintf(c.title, whale); !d.HasText(title) {
				t.Errorf("要删的那一问没写「%s」：%q", title, d.Texts())
			}
		})
	}
}
