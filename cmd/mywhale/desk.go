package main

import (
	"log"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/theme"
)

// desk 是开着的主窗口和它要记住的东西。
type desk struct {
	model    *app.Window
	win      *mygo.Window
	settings *mygo.Window
	state    string
	summoner string // 正注册着的全局快捷键
	shown    func() // 第一次显示出来时叫一次
	wanted   *spot  // 窗口还没开好时点了通知，开好了再去
}

func (d *desk) open() {
	d.model.PickFiles = func() []string {
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.win, Multiple: true, ButtonLabel: "添加"})
		if err != nil {
			return nil // 取消也走这里
		}
		return files
	}
	d.model.PickFolder = func() string {
		at, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.win, Directory: true, ButtonLabel: "就盯它"})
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
			log.Println("全局快捷键没注册上：", err)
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
			log.Println("窗口的样子没存下来：", err)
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

func (d *desk) openSettings() {
	if d.settings != nil {
		d.settings.Show()
		d.settings.Focus()
		return
	}
	v := &app.Settings{
		Summon: ui.NewSignal(d.model.Summon()), Login: ui.NewSignal(mygo.App.OpenAtLogin()), Text: d.model.Text, Updates: d.model.Updates(),
		SetSummon: func(k ui.KeyShortcut) error {
			if err := d.bind(k); err != nil {
				return err
			}
			d.model.SetSummon(k)
			return nil
		},
		SetLogin: mygo.App.SetOpenAtLogin,
	}
	v.Recording = func(on bool) {
		if on {
			d.bind(ui.KeyShortcut{})
		} else if d.summoner == "" {
			d.bind(d.model.Summon())
		}
	}
	d.settings = mygo.NewWindow(mygo.WindowOptions{Title: "设置", Width: int(theme.SettingsWidth), Height: int(v.Height()), DisableResize: true, Content: ui.View(v.View)})
	d.settings.OnClosed(func() { d.settings = nil })
}
