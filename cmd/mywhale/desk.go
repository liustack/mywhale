package main

import (
	"log"
	"math"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// desk 是开着的主窗口和它要记住的东西。
type desk struct {
	model    *app.Window
	win      *mygo.Window
	settings *mygo.Window
	prefs    *app.Settings // 设置窗口里的东西，第一次打开时做
	skills   shelf[*app.SkillsWindow]
	plugs    shelf[*app.ConnectorsWindow]
	sv       app.Services
	state    string
	summoner string // 正注册着的全局快捷键
	shown    func() // 第一次显示出来时叫一次
	wanted   *spot  // 窗口还没开好时点了通知，开好了再去
}

func (d *desk) open() {
	d.model.PickFiles = func() []string {
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.win, Multiple: true, ButtonLabel: locales.PickAdd()})
		if err != nil {
			return nil // 取消也走这里
		}
		return files
	}
	d.model.PickFolder = func() string {
		at, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.win, Directory: true, ButtonLabel: locales.PickWatch()})
		if err != nil || len(at) == 0 {
			return "" // 取消也走这里
		}
		return at[0]
	}
	d.model.Peek.Show = func(paths []string, at int, from func(int) (ui.Rect, bool)) error {
		return d.win.PreviewFiles(mygo.PreviewOptions{Files: paths, Index: at, Source: func(i int) (mygo.Rectangle, bool) {
			r, ok := from(i)
			return mygo.Rectangle{X: int(r.X), Y: int(r.Y), Width: int(r.W), Height: int(r.H)}, ok
		}})
	}
	d.model.Settings = d.openSettings
	d.model.Skills = d.openSkills
	d.model.Connectors = d.openConnectors
	d.win = mygo.NewWindow(mygo.WindowOptions{
		Title: "mywhale", Width: int(theme.WindowWidth), Height: int(theme.WindowHeight), MinWidth: int(theme.WindowMinWidth), MinHeight: int(theme.WindowMinHeight),
		TitleBarStyle: mygo.TitleBarHiddenInset,
		StateKey:      "main",
		Content:       ui.View(d.model.View),
	})
	d.win.OnClose(func(e *mygo.CloseEvent) {
		if !e.Quitting {
			e.PreventDefault()
			d.keep()
			d.win.Hide()
		}
	})
	d.win.OnBlur(d.keep)
	d.win.OnShow(sync.OnceFunc(func() {
		d.shown()
		if d.wanted != nil {
			d.visit(*d.wanted)
		}
	}))
	if k := d.model.Summon(); !k.IsZero() {
		if err := d.bind(k); err != nil {
			log.Println("the global shortcut is not registered:", err)
		}
	}
}

func (d *desk) summon() {
	if d.win != nil {
		d.win.Show()
		d.win.Focus()
	}
}

// visit 唤出窗口，去通知说的那个地方。
func (d *desk) visit(at spot) {
	if d.win == nil {
		d.wanted = &at
		return
	}
	d.summon()
	d.win.Update(func() { d.model.Visit(at.whale, at.message, at.task) })
}

// keep 把窗口此刻的样子存下来。
func (d *desk) keep() {
	if d.win == nil {
		return
	}
	d.win.Update(func() {
		if err := d.model.Now().Save(d.state); err != nil {
			log.Println("the window's state is not saved:", err)
		}
	})
}

// settle 把点了还没交出去的回答交出去，退出之前叫。
func (d *desk) settle() {
	if d.win != nil {
		d.win.Update(d.model.Settle)
	}
}

// bind 换掉全局快捷键。零值是不要了。
func (d *desk) bind(k ui.KeyShortcut) error {
	if d.summoner != "" {
		mygo.GlobalShortcut.Unregister(d.summoner)
		d.summoner = ""
	}
	if k.IsZero() {
		return nil
	}
	acc := k.Accelerator()
	if err := mygo.GlobalShortcut.Register(acc, func() {
		// 已经在最前面就收起来，再按一次又回来。
		if d.win.IsFocused() {
			d.win.Hide()
			return
		}
		d.summon()
	}); err != nil {
		return err
	}
	d.summoner = acc
	return nil
}

// openSettings 打开设置，翻到 at 那一页，空的是上次那一页。大小由里面的东西定，拉不动。
// 先不显示，头一帧量好了多高再出来，不当着人的面变大小。
func (d *desk) openSettings(at app.Pane) {
	if d.prefs == nil {
		d.prefs = d.newPrefs()
	}
	if d.settings != nil {
		d.settings.Update(func() { d.prefs.Go(at) })
		d.settings.Show()
		d.settings.Focus()
		return
	}
	d.prefs.Summon.Set(d.model.Summon())
	d.prefs.Login.Set(mygo.App.OpenAtLogin())
	d.prefs.Language.Set(language())
	d.prefs.Go(at)
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: d.prefs.Name(), Width: int(theme.SettingsWide(d.model.Text.Peek())), Height: int(theme.SettingsWidth), Hidden: true,
		TitleBarStyle: mygo.TitleBarHidden, TrafficLightPosition: &mygo.Point{X: theme.TabLightsX, Y: theme.TabLightsY},
		DisableResize: true, DisableMinimize: true, DisableMaximize: true, DisableFullScreen: true,
		Content: ui.View(d.prefs.View),
	})
	d.settings = w
	w.OnReadyToShow(func() { w.Center(); w.Show() })
	w.OnClosed(func() { d.settings = nil; d.keep() }) // 停在哪一页也记下来
}

// newPrefs 做设置窗口里的东西。它一直留着，窗口关了再开，写到一半的还在。
func (d *desk) newPrefs() *app.Settings {
	v := app.NewSettings(d.sv, d.model.Pane)
	v.Summon, v.Login, v.Text, v.Updates = ui.NewSignal(d.model.Summon()), ui.NewSignal(mygo.App.OpenAtLogin()), d.model.Text, d.model.Updates()
	v.SetSummon = func(k ui.KeyShortcut) error {
		if err := d.bind(k); err != nil {
			return err
		}
		d.model.SetSummon(k)
		return nil
	}
	v.SetLogin = mygo.App.SetOpenAtLogin
	v.Language, v.Languages, v.SetLanguage = ui.NewSignal(language()), mygo.App.Languages(), mygo.App.SetLocale
	v.Recording = func(on bool) {
		if on {
			d.bind(ui.KeyShortcut{})
		} else if d.summoner == "" {
			d.bind(d.model.Summon())
		}
	}
	v.PickFolders = func() []string {
		return pick(mygo.OpenDialogOptions{Parent: d.settings, Directory: true, CreateDirectories: true, ButtonLabel: locales.PickAdd()})
	}
	v.Fit = d.fit
	v.Visit = func(whale, task int64) { d.visit(spot{whale: whale, task: task}) }
	v.Title = func(title string) {
		if d.settings != nil {
			d.settings.SetTitle(title)
		}
	}
	return v
}

// pick 打开系统的选择窗口，能选好几样。
func pick(o mygo.OpenDialogOptions) []string {
	o.Multiple = true
	paths, err := mygo.Dialog.Open(o)
	if err != nil {
		return nil // 取消也走这里
	}
	return paths
}

// shelf 是技能或连接器的窗口，和里面的东西。里面的一直留着，窗口关了再开，写到一半的还在。
type shelf[T interface{ View() }] struct {
	in  T
	win *mygo.Window
}

// open 打开这个窗口，do 在里面翻到该停的地方。它记得自己上次多大、在哪。
func (k *shelf[T]) open(key string, lib *app.Library, do func()) {
	if k.win != nil {
		k.win.Update(do)
		k.win.Show()
		k.win.Focus()
		return
	}
	do()
	k.win = mygo.NewWindow(mygo.WindowOptions{
		Title: lib.Name(), Width: int(theme.LibraryWidth), Height: int(theme.LibraryHeight), MinWidth: int(theme.LibraryLeast), MinHeight: int(theme.LibraryShort),
		TitleBarStyle: mygo.TitleBarHiddenInset, StateKey: key, Content: ui.View(k.in.View),
	})
	lib.Title = k.win.SetTitle
	k.win.OnClosed(func() { k.win, lib.Title = nil, nil })
}

// openSkills 打开技能的窗口。
func (d *desk) openSkills(at skills.At) {
	k := &d.skills
	if k.in == nil {
		k.in = app.NewSkillsWindow(d.sv, d.model.Text, func() []string {
			return pick(mygo.OpenDialogOptions{Parent: k.win, ButtonLabel: locales.PickAdd()})
		})
	}
	k.open("skills", k.in.Library, func() { k.in.Show(at) })
}

// openConnectors 打开连接器的窗口。
func (d *desk) openConnectors(at connectors.At) {
	k := &d.plugs
	if k.in == nil {
		k.in = app.NewConnectorsWindow(d.sv, d.model.Text)
	}
	k.open("connectors", k.in.Library, func() { k.in.Show(at) })
}

// language 是选定的语言，没选过是空的。在「系统设置」里选的带着地区，比如 zh-Hans-CN，
// 对到我们有的那一种。
func language() string {
	chosen := mygo.App.ChosenLocale()
	if chosen == "" {
		return ""
	}
	return i18n.Match([]string{chosen}, mygo.App.Languages())
}

// fit 让设置窗口跟着里面的东西变大小。
func (d *desk) fit(width, height float32) {
	if w := d.settings; w != nil {
		was := w.Bounds()
		w.SetBounds(placed(was, width, height, mygo.Screen.DisplayMatching(was).WorkArea))
	}
}

// placed 是窗口换了大小以后摆在哪：左上角不动，底下或右边放不下就往里挪，再大也不出 area。
func placed(was mygo.Rectangle, width, height float32, area mygo.Rectangle) mygo.Rectangle {
	b := mygo.Rectangle{Width: min(int(math.Ceil(float64(width))), area.Width), Height: min(int(math.Ceil(float64(height))), area.Height)}
	b.X = max(min(was.X, area.X+area.Width-b.Width), area.X)
	b.Y = max(min(was.Y, area.Y+area.Height-b.Height), area.Y)
	return b
}
