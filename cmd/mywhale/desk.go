package main

import (
	"context"
	"errors"
	"log"
	"math"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/gallery"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/app/pages"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/page/view"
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
	viewer   *view.Viewer // 打开网页的那个
	finder   *finderMenu  // 访达右键菜单里那一项，没有就是 nil
	state    string
	summoner string      // 正注册着的全局快捷键
	quick    *quickPanel // 它叫出来的小面板
	panels   panelSystem
	shown    func()         // 第一次显示出来时叫一次
	wanted   *spot          // 窗口还没开好时点了通知，开好了再去
	hushed   []notices.Kind // 窗口还没开好时在通知上关掉的，开好了再关
	pressed  []func()       // 窗口还没开好时在通知上按的，开好了再办
	press    func(p engine.Press) error
	waits    func(p engine.Press) bool // 通知上写的那句答的提问还等着没有
	ready    func(do func())           // 引擎起完了再做，不等它
	locked   bool                      // 屏幕锁着
	brought  *arrivals                 // 从 Dock、「打开方式」和访达右键菜单送来的文件
	saved    app.Saved
	early    func() bool  // 开窗之前要做的，返回 true 就不开了
	quit     func() error // 窗口都关了以后叫
	opening  *app.Opening // 数据更新得久时先开的那个样子
	holding  bool         // 数据还在更新
	leaving  bool         // 更新到一半时说了要退出
	gallery  bool         // 点文件打开画廊，见 options
	unseen   func(*desk)  // 谁也看不见地查一遍自己，见 rehearsal。平常是 nil
}

func newDesk(state string) *desk {
	saved, err := app.Load(state)
	if err != nil {
		log.Println("the window's last state cannot be read, starting afresh:", err)
	}
	d := &desk{state: state, saved: saved, panels: realPanels(), shown: func() {}, early: func() bool { return false }, quit: func() error { return nil }}
	d.press = func(engine.Press) error { return errors.New(locales.ErrorNotReady()) } // 假数据没有引擎
	d.waits = func(engine.Press) bool { return false }
	d.ready = func(do func()) { do() }
	d.brought = newArrivals(func(files []string, refused error) {
		d.summon()
		d.win.Update(func() {
			d.model.Take(files)
			if refused != nil {
				d.model.Tell(refusal(refused))
			}
		})
	})
	return d
}

// move 在打开了的数据库上搭好其余的，交给窗口用。
func (d *desk) move(ctx context.Context, p plan, on opened) error {
	h, err := furnish(ctx, p, on)
	if err != nil {
		return err
	}
	d.sv, d.quit, d.shown, d.viewer, d.finder = h.live.Services(), h.close, h.settled, h.viewer, h.plan.finder
	d.press, d.waits, d.ready = h.live.Press, h.live.Unanswered, h.ready
	mygo.Power.OnResume(h.engine.Woke)
	mygo.App.OnLocaleChanged(func(string) { h.reworded() })
	if h.updater != nil {
		d.early = func() bool { return h.updater.InstallAtLaunch(h.ctx) }
	}
	return nil
}

// start 是平常的打开：东西都齐了才出窗口。直到退出，返回退出的代码。
func (d *desk) start() int {
	d.dress()
	return show(d, func() {
		if d.early() {
			return
		}
		d.win = d.frame(d.model.View)
		begun := sync.OnceFunc(d.begun)
		d.win.OnShow(begun)
		if d.unseen != nil {
			d.win.OnReadyToShow(begun) // 谁也看不见的窗口不算出来过
		}
		d.binds()
	})
}

// hold 先开窗说正在更新数据，u 完了叫 then。
func (d *desk) hold(u *upgrading, then func()) {
	d.holding = true
	d.opening = app.NewOpening(d.saved)
	d.win = d.frame(d.opening.View)
	go func() {
		select {
		case <-u.undoing:
			d.win.Update(d.opening.Undo)
			<-u.done
		case <-u.done:
		}
		mygo.App.WhenReady(func() {
			d.holding = false
			then()
		})
	}()
}

// take 把正说着更新数据的窗口换成真的。
func (d *desk) take() {
	if d.leaving {
		mygo.App.Quit()
		return
	}
	if d.early() {
		return
	}
	d.dress()
	d.win.Update(func() { d.opening.Done(d.model, d.begun) })
	if !d.win.IsVisible() {
		d.win.Show() // 等的时候关掉了，现在能用了
	}
	d.binds()
}

// begun 是真的窗口头一次出来了。
func (d *desk) begun() {
	for _, k := range d.hushed { // 在 shown 之前：引擎正在起的那一会儿不收
		d.mute(k)
	}
	d.hushed = nil
	d.shown()
	if d.unseen != nil {
		go d.unseen(d)
	}
	for _, do := range d.pressed { // 在 shown 之后：要引擎动起来才办得了
		do()
	}
	d.pressed = nil
	if d.wanted != nil {
		d.visit(*d.wanted)
	}
	d.brought.open()
}

// leave 是要退出了。数据更新到一半不停，做完再退，窗口先收起来。
func (d *desk) leave(e *mygo.QuitEvent) {
	if d.holding {
		if !e.SessionEnding {
			e.PreventDefault()
			d.leaving = true
			d.win.Hide()
		}
		return
	}
	if k := &d.skills; k.win != nil && k.in.Unsaved() && !e.SessionEnding { // 正改着一个技能，先问存不存，答完再退
		e.PreventDefault()
		if d.unseen == nil {
			k.win.Show()
			k.win.Focus()
		}
		k.win.Update(func() { k.in.Leave(mygo.App.Quit) })
		return
	}
	d.settle()
	d.keep()
}

// dress 做好主窗口里的东西和菜单。
func (d *desk) dress() {
	d.model = app.NewWindow(d.sv, d.saved)
	kit.Region = mygo.App.Region
	d.looks() // 菜单要先知道有画廊
	mygo.App.SetMenu(d.model.Menu(func(do func()) {
		if d.win != nil {
			d.win.Show()
			d.win.Update(do)
		}
	}))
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
	d.model.Peek.Draw = files.Draw
	d.model.Peek.Open, d.model.Peek.Reveal = mygo.Shell.OpenPath, mygo.Shell.RevealItem
	d.model.Peek.Browse, d.model.Pages.Web = browse, mygo.Shell.OpenExternal
	if d.viewer != nil {
		d.model.Pages.Run = func(path string, h pages.Hear) pages.Running {
			return d.viewer.Run(d.win, path, view.Hear{
				View: func(v *mygo.WebView) { h.View(v) }, Drawn: h.Drawn, Failed: h.Failed, Stuck: h.Stuck, Leads: h.Leads, Sounds: h.Sounds,
			})
		}
	}
	d.model.Grow = d.grow
	d.model.Settings = d.openSettings
	d.model.Skills = d.openSkills
	d.model.Connectors = d.openConnectors
	if at := credits(); at != "" {
		d.model.Credits = func() error { return mygo.Shell.OpenPath(at) }
	}
}

// looks 接上看文件：画廊，带 -gallery=false 时是系统的快速查看。
func (d *desk) looks() {
	d.model.Peek.Show = func(paths []string, at int, from func(int) (ui.Rect, bool)) error {
		return d.win.PreviewFiles(mygo.PreviewOptions{Files: paths, Index: at, Source: func(i int) (mygo.Rectangle, bool) {
			r, ok := from(i)
			return mygo.Rectangle{X: int(r.X), Y: int(r.Y), Width: int(r.W), Height: int(r.H)}, ok
		}})
	}
	if !d.gallery {
		return
	}
	d.model.UseGallery(gallery.Options{
		Window:  func() uintptr { return d.win.NativeHandle() },
		Forward: func(ev uintptr) bool { return d.win.ForwardEvent(ev) },
		Open:    mygo.Shell.OpenPath, Reveal: mygo.Shell.RevealItem,
		Trial: gallery.TrialFromEnv(),
	})
}

// grow 为开一栏撑宽主窗口，返回它会是多宽。全屏时改不了。
func (d *desk) grow(width float32) float32 {
	was := d.win.Bounds()
	if d.win.IsFullScreen() {
		return float32(was.Width)
	}
	to := grown(was, width, mygo.Screen.DisplayMatching(was).WorkArea)
	if to != was {
		// 界面正在办这一下点击，当场改大小会在里面再画一帧，另起一个排到它后面。
		go d.win.SetBounds(to)
	}
	return float32(to.Width)
}

// grown 是主窗口撑到 width 宽以后摆在哪：左边不动，右边放不下就往左挪，再宽也不出 area。
// 高矮不动，从不变窄。
func grown(was mygo.Rectangle, width float32, area mygo.Rectangle) mygo.Rectangle {
	to := was
	to.Width = max(was.Width, min(int(math.Ceil(float64(width))), area.Width))
	if to.Width > was.Width {
		to.X = max(min(was.X, area.X+area.Width-to.Width), area.X)
	}
	return to
}

// frame 开主窗口。
func (d *desk) frame(view func()) *mygo.Window {
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "MyWhale", Width: int(theme.WindowWidth), Height: int(theme.WindowHeight), MinWidth: int(theme.WindowMinWidth), MinHeight: int(theme.WindowMinHeight),
		TitleBarStyle: mygo.TitleBarHiddenInset,
		StateKey:      "main", Unseen: d.unseen != nil,
		Content: ui.View(view),
	})
	w.OnClose(func(e *mygo.CloseEvent) {
		if e.Quitting {
			return
		}
		e.PreventDefault()
		keys := commanded()
		w.Update(func() { // 不等它做完就回来，所以收不收窗口也在里面定
			if d.model != nil && d.model.Shut(keys) {
				return
			}
			d.keep()
			w.Hide()
		})
	})
	w.OnBlur(d.keep)
	return w
}

// binds 做好小面板，注册叫它出来的全局快捷键。
func (d *desk) binds() {
	if d.unseen != nil {
		return // 用户自己开着的那个正用着这个快捷键
	}
	d.quick = newQuickPanel(d, d.panels)
	if k := d.model.Summon(); !k.IsZero() {
		if err := d.bind(k); err != nil {
			log.Println("the global shortcut is not registered:", err)
		}
	}
}

func (d *desk) summon() {
	if d.win != nil && d.unseen == nil { // 谁也看不见的那个，叫出来就让人看见了
		d.win.Show()
		d.win.Focus()
	}
}

// visit 唤出窗口，去通知说的那个地方。
func (d *desk) visit(at spot) {
	if d.model == nil || d.win == nil {
		d.wanted = &at
		return
	}
	d.summon()
	d.win.Update(func() { d.model.Visit(at.whale, at.message, at.task) })
}

// hush 关掉一类通知，不唤出窗口。
func (d *desk) hush(k notices.Kind) {
	if d.model == nil || d.win == nil {
		d.hushed = append(d.hushed, k)
		return
	}
	d.ready(func() { d.mute(k) })
}

func (d *desk) mute(k notices.Kind) {
	err := d.sv.Notices.Mute(k, true)
	d.win.Update(func() { d.model.Hushed(k, err) })
}

// act 办通知上按的一颗按钮，或者写的一句回答，不唤出窗口。没算数的，等窗口到了最前面再说。
// 写的那句不丢：提问还等着，就留在它的卡片里。
//
// 屏幕锁着时按的不算：谁都按得到，而界面框架没有给系统那个「先解锁」的选项。
func (d *desk) act(at spot, p engine.Press) {
	press := func() error { return d.press(p) }
	if d.locked {
		press = func() error { return errors.New(locales.ErrorScreenLocked()) }
	}
	do := func() {
		d.ready(func() {
			if err := press(); err != nil {
				said := app.Unsent{Ask: p.Ask, Text: p.Text, Waits: func() bool { return d.waits(p) }}
				d.win.Update(func() {
					d.model.NotSent(err, said, func() { d.model.Visit(at.whale, at.message, at.task) })
				})
			}
		})
	}
	if d.model == nil || d.win == nil {
		d.pressed = append(d.pressed, do)
		return
	}
	do()
}

// keep 把窗口此刻的样子存下来。
func (d *desk) keep() {
	if d.model == nil || d.win == nil {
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
	if d.model != nil && d.win != nil {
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
	if err := mygo.GlobalShortcut.Register(acc, d.quick.toggle); err != nil {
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
		if d.unseen != nil { // 叫到前面来就让人看见了
			return
		}
		d.settings.Show()
		d.settings.Focus()
		return
	}
	d.prefs.Summon.Set(d.model.Summon())
	d.prefs.Login.Set(mygo.App.OpenAtLogin())
	d.prefs.Language.Set(language())
	d.askFinder()
	d.prefs.Go(at)
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: d.prefs.Name(), Width: int(theme.SettingsWide(d.model.Text.Peek())), Height: int(theme.SettingsWidth), Hidden: d.unseen == nil, Unseen: d.unseen != nil,
		TitleBarStyle: mygo.TitleBarHidden, TrafficLightPosition: &mygo.Point{X: theme.TabLightsX, Y: theme.TabLightsY},
		DisableResize: true, DisableMinimize: true, DisableMaximize: true, DisableFullScreen: true,
		Content: ui.View(d.prefs.View),
	})
	d.settings = w
	if d.unseen == nil {
		w.OnReadyToShow(func() { w.Center(); w.Show() })
	}
	w.OnFocus(d.askFinder)                            // 可能刚从系统设置回来
	w.OnClosed(func() { d.settings = nil; d.keep() }) // 停在哪一页也记下来
}

// askFinder 重问一次访达右键菜单开没开，系统设置里也拨得动它。
func (d *desk) askFinder() {
	if d.finder == nil || d.prefs == nil {
		return
	}
	now := d.finderNow() // 几毫秒的事
	if d.settings == nil {
		d.prefs.Finder.Set(now)
		return
	}
	d.settings.Update(func() { d.prefs.Finder.Set(now) })
}

func (d *desk) finderNow() app.FinderMenu {
	now, err := d.finder.now(context.Background())
	if err != nil {
		log.Println("the item in Finder's menu:", err)
	}
	return now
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
	if d.finder != nil {
		v.Finder, v.OpenFinder = ui.NewSignal(app.FinderMenu{}), manageFinder
		v.SetFinder = func(on bool) app.FinderMenu {
			if err := d.finder.set(context.Background(), on); err != nil {
				log.Println("the item in Finder's menu:", err)
			}
			return d.finderNow()
		}
	}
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

// shelf 是技能或连接器的窗口，和里面的东西。里面的一直留着，窗口关了再开，写到一半的能接着写。
type shelf[T interface {
	View()
	Closed()
	Unsaved() bool
	Leave(then func())
}] struct {
	in  T
	win *mygo.Window
}

// open 打开这个窗口，do 在里面翻到该停的地方。它记得自己上次多大、在哪。unseen 是开了也谁都看不见，见 rehearsal。
func (k *shelf[T]) open(key string, lib *app.Library, unseen bool, do func()) {
	if k.win != nil {
		k.win.Update(do)
		if unseen { // 叫到前面来就让人看见了
			return
		}
		k.win.Show()
		k.win.Focus()
		return
	}
	do()
	k.win = mygo.NewWindow(mygo.WindowOptions{
		Title: lib.Name(), Width: int(theme.LibraryWidth), Height: int(theme.LibraryHeight), MinWidth: int(theme.LibraryLeast), MinHeight: int(theme.LibraryShort),
		TitleBarStyle: mygo.TitleBarHiddenInset, StateKey: key, Unseen: unseen, Content: ui.View(k.in.View),
	})
	lib.Title = k.win.SetTitle
	k.win.OnClose(func(e *mygo.CloseEvent) {
		if e.Quitting || !k.in.Unsaved() { // 退出在 leave 里问过了
			return
		}
		e.PreventDefault()
		k.win.Update(func() { k.in.Leave(k.win.Close) })
	})
	k.win.OnClosed(func() {
		k.win, lib.Title = nil, nil
		k.in.Closed()
	})
}

// openSkills 打开技能的窗口。
func (d *desk) openSkills(at skills.At) {
	k := &d.skills
	if k.in == nil {
		k.in = app.NewSkillsWindow(d.sv, d.model.Text)
		k.in.Talk = func(p skills.Place) { d.visit(spot{whale: p.Whale, message: p.From}) }
		k.in.Card = func(dr skills.Draft) { // 写好的草稿去主窗口里那张卡片上收下
			d.summon()
			d.win.Update(func() { d.model.ShowDraft(dr) })
		}
	}
	k.open("skills", k.in.Library, d.unseen != nil, func() { k.in.Show(at) })
}

// openConnectors 打开连接器的窗口。
func (d *desk) openConnectors(at connectors.At) {
	k := &d.plugs
	if k.in == nil {
		k.in = app.NewConnectorsWindow(d.sv, d.model.Text)
	}
	k.open("connectors", k.in.Library, d.unseen != nil, func() { k.in.Show(at) })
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
