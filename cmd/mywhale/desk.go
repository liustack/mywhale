package main

import (
	"log"
	"math"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// desk 是开着的主窗口和它要记住的东西。
type desk struct {
	model    *app.Window
	win      *mygo.Window
	settings *mygo.Window
	prefs    *app.Settings // 设置窗口里的东西，第一次打开时做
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

// openSettings 打开设置，翻到 at 那一页的 id 那一项，空的是上次那一页。只能拉高，不能拉宽。
func (d *desk) openSettings(at app.Pane, id int64) {
	if d.prefs == nil {
		d.prefs = d.newPrefs()
	}
	if d.settings != nil {
		d.settings.Update(func() { d.prefs.Show(at, id) })
		d.settings.Show()
		d.settings.Focus()
		return
	}
	d.prefs.Summon.Set(d.model.Summon())
	d.prefs.Login.Set(mygo.App.OpenAtLogin())
	d.prefs.Language.Set(language())
	d.prefs.Show(at, id)
	wide := int(theme.SettingsWide(d.model.Text.Peek()))
	d.settings = mygo.NewWindow(mygo.WindowOptions{
		Title: d.prefs.Name(), Width: wide, Height: int(theme.SettingsHeight),
		MinWidth: wide, MaxWidth: wide, MinHeight: int(theme.SettingsLeast),
		TitleBarStyle: mygo.TitleBarHiddenInset, DisableMinimize: true, DisableMaximize: true, DisableFullScreen: true,
		Content: ui.View(d.prefs.View),
	})
	d.settings.OnClosed(func() { d.settings = nil })
}

// newPrefs 做设置窗口里的东西。它一直留着，窗口关了再开，写到一半的还在。
func (d *desk) newPrefs() *app.Settings {
	v := app.NewSettings(d.sv)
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
	pick := func(o mygo.OpenDialogOptions) []string {
		o.Parent, o.Multiple = d.settings, true
		paths, err := mygo.Dialog.Open(o)
		if err != nil {
			return nil // 取消也走这里
		}
		return paths
	}
	v.PickFiles = func() []string { return pick(mygo.OpenDialogOptions{ButtonLabel: locales.PickAdd()}) }
	v.PickFolders = func() []string {
		return pick(mygo.OpenDialogOptions{Directory: true, CreateDirectories: true, ButtonLabel: locales.PickAdd()})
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

// language 是选定的语言，没选过是空的。在「系统设置」里选的带着地区，比如 zh-Hans-CN，
// 对到我们有的那一种。
func language() string {
	chosen := mygo.App.ChosenLocale()
	if chosen == "" {
		return ""
	}
	return i18n.Match([]string{chosen}, mygo.App.Languages())
}

// fit 改设置窗口的宽，右边挪 right，不出屏幕。先松开挡路的那道限制再改，免得中间闪一下。
func (d *desk) fit(width, right float32) {
	w := d.settings
	if w == nil {
		return
	}
	b := w.Bounds()
	area := mygo.Screen.DisplayMatching(b).WorkArea
	edge, was := b.X+b.Width+int(math.Round(float64(right))), b.Width
	b.Width = min(int(width), area.Width)
	b.X = max(min(edge, area.X+area.Width)-b.Width, area.X)
	least, most := func() { w.SetMinimumSize(b.Width, int(theme.SettingsLeast)) }, func() { w.SetMaximumSize(b.Width, 0) }
	first, last := least, most
	if b.Width > was {
		first, last = most, least
	}
	first()
	w.SetBounds(b)
	last()
}
