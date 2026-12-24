// mywhale 的程序入口：一个主窗口，关掉窗口还在，随时按快捷键唤回来。
// 引擎接进来之前，里面是演示用的假数据。
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

func main() {
	history := flag.Int("history", 400, "演示数据里有多少条旧消息")
	look := flag.String("theme", "", "强制 light 或 dark，不写跟随系统")
	state := flag.String("state", "", "上次的样子存在哪个文件，不写放在应用数据目录")
	flag.Parse()
	if err := run(*history, *look, *state); err != nil {
		log.Fatal(err)
	}
}

func run(history int, look, state string) error {
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	if state == "" {
		dir, err := mygo.App.Path(mygo.PathUserData)
		if err != nil {
			return err
		}
		state = filepath.Join(dir, "window.json")
	}
	saved, err := app.Load(state)
	if err != nil {
		return err
	}
	switch look {
	case "":
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		return errors.New("-theme 只认 light 和 dark")
	}

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	world := fake.New(time.Now, history)
	d := &desk{state: state, model: app.NewWindow(world.Services(), saved)}

	mygo.App.SetLanguages("zh-Hans")
	mygo.App.SetMenu(d.model.Menu(func(do func()) {
		if d.win != nil {
			d.win.Show()
			d.win.Update(do)
		}
	}))
	mygo.App.OnSecondInstance(func([]string, string) { d.summon() })
	mygo.App.OnActivate(func(visible bool) {
		if !visible {
			d.summon()
		}
	})
	mygo.App.OnWindowAllClosed(func() {}) // 窗口关了，鲸鱼还在干活
	mygo.App.OnQuit(d.keep)
	mygo.App.WhenReady(func() {
		d.open()
		go world.Run(ctx)
	})
	return mygo.App.Run()
}

// desk 是开着的主窗口和它要记住的东西。
type desk struct {
	model    *app.Window
	win      *mygo.Window
	settings *mygo.Window
	state    string
	summoner string // 正注册着的全局快捷键
}

func (d *desk) open() {
	d.model.PickFiles = func() []string {
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.win, Multiple: true, ButtonLabel: "添加"})
		if err != nil {
			return nil // 取消也走这里
		}
		return files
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
		Vibrancy:      mygo.VibrancySidebar,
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
		Summon: ui.NewSignal(d.model.Summon()), Login: ui.NewSignal(mygo.App.OpenAtLogin()), Text: d.model.Text,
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
	d.settings = mygo.NewWindow(mygo.WindowOptions{Title: "设置", Width: 460, Height: 236, DisableResize: true, Content: ui.View(v.View)})
	d.settings.OnClosed(func() { d.settings = nil })
}
