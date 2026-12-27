package main

import (
	"math"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// glance 是键盘去了别处以后，隔多久看一眼鼠标键松开没有。
const glance = 50 * time.Millisecond

// quickPanel 是全局快捷键叫出来的小面板那个窗口。它浮在所有应用上面，全屏的也是，有键盘但不激活 MyWhale，
// 收起来以后你原来在用的应用接着有键盘。里面的东西见 app.Quick。只在主线程上用。
type quickPanel struct {
	d    *desk
	in   *app.Quick
	win  *mygo.Window
	area mygo.Rectangle // 这一次出现在哪块屏幕上
	high float32
	sys  panelSystem
}

// panelSystem 是框架没给、直接问系统的两样。测试里换成假的。
type panelSystem struct {
	// pressed 报告鼠标键这会儿按着没有。
	pressed func() bool
	// apart 让一个窗口不跟着应用一起隐藏。
	apart func(win uintptr)
}

func realPanels() panelSystem {
	return panelSystem{
		pressed: func() bool {
			return objc.Send[uint64](objc.ID(objc.GetClass("NSEvent")), objc.RegisterName("pressedMouseButtons")) != 0
		},
		// 按过 Cmd+H 的应用，平常的窗口一露面，系统就把它别的窗口也全放出来。
		apart: func(win uintptr) { objc.ID(win).Send(objc.RegisterName("setCanHide:"), false) },
	}
}

// newQuickPanel 做好窗口，先不显示，头一次按快捷键就能马上出来。
func newQuickPanel(d *desk, sys panelSystem) *quickPanel {
	p := &quickPanel{d: d, in: d.model.Quick(), high: 2 * theme.QuickRadius, sys: sys}
	p.in.Away, p.in.Fit = p.hide, p.fit
	p.in.Open = func(whale int64) {
		p.hide()
		d.summon()
		if whale != 0 {
			d.win.Update(func() { d.model.Latest(whale) })
		}
	}
	p.in.Stay = func() { p.win.Focus() }
	p.win = mygo.NewWindow(mygo.WindowOptions{
		Title: locales.QuickLabel(), Width: int(theme.QuickWidth), Height: int(p.high), Hidden: true,
		Panel: true, Frameless: true, CornerRadius: int(theme.QuickRadius), Transparent: true,
		DisableResize: true, DisableMinimize: true, DisableMaximize: true, DisableFullScreen: true,
		Content: ui.View(p.in.View),
	})
	sys.apart(p.win.NativeHandle())
	p.win.OnClose(func(e *mygo.CloseEvent) {
		if !e.Quitting {
			e.PreventDefault()
			p.hide()
		}
	})
	p.win.OnFocus(func() { d.model.Hush(true) })
	p.win.OnBlur(p.left)
	return p
}

// toggle 是按了全局快捷键：没在就出来，在就收起来。
func (p *quickPanel) toggle() {
	if p.win.IsVisible() {
		p.hide()
		return
	}
	p.win.Update(func() {
		p.in.Come()
		p.area = mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
		p.win.SetBounds(perched(p.area, p.high))
		p.d.model.Hush(true)
		p.win.Show()
	})
}

func (p *quickPanel) hide() {
	p.d.model.Hush(false)
	p.win.Hide()
	p.d.keep()
}

// left 是键盘去了别处：点了别的地方就收起来。也可能是去访达里按住一个文件，正要拖过来，
// 所以等鼠标键松开再看。文件放在面板上的话，它已经把键盘要回来了。
func (p *quickPanel) left() {
	p.d.model.Hush(false)
	p.watch(false)
}

// watch 过一会儿看一眼。up 是上一眼鼠标键已经松着，两眼都松着才收，放下文件比松手晚一点点到。
func (p *quickPanel) watch(up bool) {
	time.AfterFunc(glance, func() {
		mygo.App.WhenReady(func() {
			switch down := p.sys.pressed(); {
			case !p.win.IsVisible() || p.win.IsFocused():
			case down || !up:
				p.watch(!down)
			default:
				p.hide()
			}
		})
	})
}

// fit 是里面的东西变高变矮了。
func (p *quickPanel) fit(high float32) {
	p.high = high
	if p.win.IsVisible() {
		p.win.SetBounds(perched(p.area, high))
	}
}

// perched 是小面板摆在哪：area 的正中偏上，上边不动，往下长，不出 area 的底。
func perched(area mygo.Rectangle, high float32) mygo.Rectangle {
	b := mygo.Rectangle{Width: min(int(theme.QuickWidth), area.Width), Y: area.Y + int(float32(area.Height)*theme.QuickShare/100)}
	b.X = area.X + (area.Width-b.Width)/2
	b.Height = min(int(math.Ceil(float64(high))), area.Y+area.Height-b.Y)
	return b
}
