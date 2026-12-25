// The mygo side of the parity bench: the scenes of parity/scene, drawn with
// mywhale's theme and components. It opens one window without taking the
// keyboard, prints its number, and obeys the lines of its standard input, the
// same ones as the reference's (parity/ref), until that closes.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/parity/scene"
	"github.com/liustack/mywhale/parity/textview"
	"github.com/liustack/mywhale/theme"
)

func main() {
	name := flag.String("scene", "text", "which scene to draw")
	look := flag.String("theme", "light", "light or dark")
	x := flag.Int("x", 80, "left edge of the window")
	y := flag.Int("y", 80, "top edge of the window")
	proposed := flag.Bool("proposed", false, "draw with what would bring the theme to the system's: symbols at AppKit's size, its caret, its focus ring")
	system := flag.Bool("system", false, "embed the system's text view where the scene has several lines of text")
	quiet := flag.Bool("quiet", false, "never take the keyboard")
	front := flag.Bool("front", false, "draw as if the window had the keyboard")
	flag.Parse()
	if err := run(*name, *look, *x, *y, *proposed, *system, *quiet, *front); err != nil {
		log.Fatal(err)
	}
}

func run(name, look string, x, y int, proposed, system, quiet, front bool) error {
	sc, err := scene.Named(name)
	if err != nil {
		return err
	}
	switch look {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		return errors.New("-theme takes light or dark")
	}
	b := &board{scene: sc, proposed: proposed, system: system, parts: map[string]*part{}}
	mygo.App.SetLanguages("zh-Hans")
	policy := mygo.ActivationPolicyAccessory
	if quiet {
		policy = mygo.ActivationPolicyProhibited
	}
	mygo.App.SetActivationPolicy(policy)
	mygo.App.WhenReady(func() {
		b.win = mygo.NewWindow(mygo.WindowOptions{
			Title: "parity gallery", Width: sc.W, Height: sc.H, Position: &mygo.Point{X: x, Y: y},
			TitleBarStyle: mygo.TitleBarHiddenInset, Hidden: true, Content: ui.View(b.view),
		})
		b.win.ShowInactive()
		if front {
			b.pose()
		}
		fmt.Println("window", objc.Send[int](objc.ID(b.win.NativeHandle()), objc.RegisterName("windowNumber")))
	})
	go func() {
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			b.obey(in.Text())
		}
		os.Exit(0)
	}()
	return mygo.App.Run()
}

// part is what a line of the standard input may act on.
type part struct {
	el     ui.Element
	open   *ui.Signal[bool]
	text   func(from, to int) // selects, if the part edits text
	end    int
	view   *textview.View // the system's, in place of el
	offset func() float32 // how far a list is scrolled
}

func (p *part) focus() {
	if p.view != nil {
		p.view.Focus()
		return
	}
	p.el.Focus()
}

type board struct {
	scene    scene.Scene
	proposed bool
	system   bool
	win      *mygo.Window
	parts    map[string]*part
	x, y     float32 // where the mouse is
	down     bool
	whole    frame // the window's, before it changed size
}

func (b *board) view() {
	theme.Apply(ui.Current())
	if b.proposed {
		b.propose()
	}
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas), s.Position(s.Relative)).Children(func() {
		for _, c := range b.scene.Cells {
			// Text sits at the top of its cell, the rest in the middle of its
			// height, as in the reference.
			align := s.Center
			if c.Kind == "text" {
				align = s.Start
			}
			justify := s.Start
			if slices.Contains([]string{"symbol", "dot", "spin", "sign", "layers", "tile", "grade"}, c.Kind) {
				justify = s.Center
			}
			if c.Kind == "corner" {
				ui.Box().Style(s.Position(s.Absolute), s.Right(float32(b.scene.W)-c.X-c.W), s.Bottom(float32(b.scene.H)-c.Y-c.H), s.Width(c.W), s.Height(c.H), s.Background(s.RGB(255, 0, 0)))
				continue
			}
			ui.Row().Style(s.Position(s.Absolute), s.Left(c.X), s.Top(c.Y), s.Width(c.W), s.Height(c.H), s.Align(align), s.Justify(justify)).
				Children(func() { b.draw(c) })
		}
	})
}

func (b *board) draw(c scene.Cell) {
	p := &part{}
	b.parts[c.ID] = p
	no := func() {}
	switch c.Kind {
	case "text":
		p.el = ui.Text(c.Text).Style(s.FontSize(c.Size), s.FontWeight(s.Weight(c.Weight)), s.TextColor(s.Palette.Text), s.SingleLine(true))
	case "symbol":
		b.symbol(c)
	case "dot", "spin", "sign", "layers", "tile", "side", "grade":
		mark(c)
	case "button":
		switch c.State {
		case "danger":
			p.el = kit.Delete(c.Text, c.ID, no)
		case "large":
			p.el = kit.Large{}.Button(c.Text, kit.Plain, no)
		case "large-prominent":
			p.el = kit.Large{}.Button(c.Text, kit.Prominent, no)
		case "small":
			p.el = kit.SmallButton(c.Text, no)
		case "prominent", "prominent-disabled":
			p.el = kit.Button(c.Text, kit.Prominent, no).Disabled(c.State != "prominent")
		default:
			p.el = kit.Button(c.Text, kit.Plain, no).Disabled(c.State == "disabled")
		}
	case "tool":
		p.el = kit.IconButton(c.Text, "展开左栏", no)
		if b.proposed {
			below(p.el)
		}
	case "toggle":
		p.open = ui.NewSignal(c.State == "on")
		p.el = kit.Toggle(p.open, "开关", no).Disabled(c.State == "disabled")
	case "checkbox":
		p.el = ui.Checkbox(ui.NewSignal(c.State != "off"), c.Text).Disabled(c.State == "disabled")
	case "segmented":
		ui.Segmented(ui.NewSignal(0), strings.Split(c.Text, "|")...)
	case "popup":
		all := strings.Split(c.Text, "|")
		p.el = ui.Select(ui.NewSignal(all[0]), all)
	case "slider":
		p.el = ui.Slider(ui.NewSignal(0.5), 0, 1).Style(s.Width(140))
	case "progress":
		ui.Box().Style(s.Width(140)).Children(func() { kit.Meter(func() float64 { return 0.5 }) })
	case "field":
		text := c.Text
		if c.State == "empty" {
			text = ""
		}
		f := kit.Field(ui.NewSignal(text), c.Text)
		p.text, p.end = func(from, to int) { f.SetTextSelection(from, to) }, len(text)
		p.el = f.Style(s.Width(s.Fill))
		if b.proposed {
			ring(p.el)
		}
	case "area":
		text := c.Text
		if c.State == "empty" {
			text = ""
		}
		if b.system {
			b.embed(c, p, text)
			return
		}
		f := ui.TextArea(ui.NewSignal(text)).Lines(1, 9).Placeholder(c.Text)
		p.text, p.end = func(from, to int) { f.SetTextSelection(from, to) }, len(text)
		p.el = f.Style(s.Width(s.Fill), s.Height(s.Fill), s.BorderWidth(0), s.Background(s.Transparent), s.FontSize(theme.SizeBody), s.PlaceholderColor(theme.Secondary))
	case "avatar":
		p.el = whales.Face(whales.NewLook(c.Text, nil), c.Text, func() whales.State { return whales.Idle }, c.Size)
	case "popover":
		p.open = ui.NewSignal(false)
		p.el = kit.Button("打开", kit.Plain, no)
		ui.Popover(p.el, p.open, func(panel ui.Element) {
			panel.Style(s.Width(240), s.Padding(theme.LG))
			words(c)
		})
	case "sheet":
		p.open = ui.NewSignal(false)
		p.el = kit.Button("打开", kit.Plain, no)
		kit.Dialog(p.open, 320, func(ui.Element) { words(c) })
	case "scroll":
		list, at := ui.ScrollView(), ui.NewScrollState()
		p.offset = at.Y
		list.TrackScroll(at)
		list.Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			for i := range 40 {
				ui.Row().Style(s.Height(30), s.Padding(0, 8), s.Align(s.Center), s.Shrink(0)).Children(func() { ui.Text(fmt.Sprintf("第 %d 行", i+1)).Style(s.FontSize(theme.SizeBody)) })
			}
		})
	}
}

// pose tells the window it has the keyboard, which it has not.
func (b *board) pose() {
	win, sel := objc.ID(b.win.NativeHandle()), objc.RegisterName
	win.Send(sel("delegate")).Send(sel("windowDidBecomeKey:"), objc.ID(0))
}

// embed draws the area c with the system's text view.
func (b *board) embed(c scene.Cell, p *part, text string) {
	p.view = textview.New(text, theme.SizeBody, ui.Current().Theme().Text)
	ui.OnCleanup(p.view.Close)
	all := p.view.All()
	p.end = int(all.Length)
	p.text = func(from, to int) { p.view.Select(textview.Span{Location: uint(from), Length: uint(to - from)}) }
	ui.NativeView(p.view).Style(s.Width(s.Fill), s.Height(s.Fill))
}

func words(c scene.Cell) {
	ui.Column().Style(s.Gap(theme.SM)).Children(func() {
		ui.Text(c.Text).Style(s.FontSize(theme.SizeBody), s.FontWeight(s.Semibold))
		ui.Text("它的对话和记忆都会删掉，收不回来。").Style(s.FontSize(theme.SizeBody))
	})
}

func (b *board) obey(line string) {
	words := strings.Fields(line)
	if len(words) == 0 {
		return
	}
	id := ""
	if len(words) > 1 {
		id = words[1]
	}
	switch words[0] {
	case "activate":
		b.win.Focus()
	case "rest":
		objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication")).Send(objc.RegisterName("deactivate"))
	}
	switch words[0] {
	case "hover", "press":
		for _, c := range b.scene.Cells {
			if c.ID == id {
				b.x, b.y = c.X+16, c.Y+c.H/2
			}
		}
		b.mouse(moved)
		if b.down = words[0] == "press"; b.down {
			b.mouse(pressed)
		}
	case "leave":
		b.x, b.y = 4, 44
		if b.down {
			b.mouse(dragged)
			b.mouse(released)
			b.down = false
		}
		b.mouse(moved)
	case "zoom", "full":
		b.win.Update(func() {
			objc.ID(b.win.NativeHandle()).Send(objc.RegisterName(map[string]string{"zoom": "performZoom:", "full": "toggleFullScreen:"}[words[0]]), 0)
		})
	case "stretch":
		go b.stretch(func(by float64) { b.size(by) }, nil)
	case "edge":
		b.corner(0, pressed)
		go b.stretch(func(by float64) { b.corner(by, dragged) }, func() { b.corner(0, released) })
	case "scroll", "over", "grab", "drag", "drop", "where":
		b.bar(words, id)
		return
	case "pull":
		for _, c := range b.scene.Cells {
			if c.ID == id {
				go b.pull(c)
			}
		}
	}
	b.win.Update(func() {
		p := b.parts[id]
		switch {
		case p == nil:
		case words[0] == "focus" || words[0] == "mark":
			p.focus()
			p.text(p.end, p.end)
		case words[0] == "select":
			p.focus()
			p.text(0, p.end)
		case words[0] == "flip" || words[0] == "open":
			p.open.Set(!p.open.Peek())
		case words[0] == "close":
			p.open.Set(false)
		}
	})
	if words[0] == "mark" {
		b.win.Update(b.compose)
	}
	if b.win.IsFocused() {
		fmt.Println("key")
	} else {
		fmt.Println("not key")
	}
}

// What the mouse does: NSEventType, and the message a view gets it by.
type act struct {
	kind uint
	name string
}

var (
	pressed  = act{1, "mouseDown:"}
	released = act{2, "mouseUp:"}
	moved    = act{5, "mouseMoved:"}
	dragged  = act{6, "mouseDragged:"}
)

// mouse gives the window's view an event made here: the user's pointer stays
// where it is.
func (b *board) mouse(a act) {
	b.win.Update(func() {
		objc.ID(b.win.NativeHandle()).Send(objc.RegisterName("firstResponder")).Send(objc.RegisterName(a.name), b.event(a))
	})
}

func (b *board) event(a act) objc.ID {
	type point struct{ X, Y float64 }
	sel := objc.RegisterName
	return objc.Send[objc.ID](objc.ID(objc.GetClass("NSEvent")),
		sel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
		a.kind, point{float64(b.x), float64(b.scene.H) - float64(b.y)}, uint(0), objc.Send[float64](objc.ID(objc.GetClass("NSProcessInfo")).Send(sel("processInfo")), sel("systemUptime")),
		objc.Send[int](objc.ID(b.win.NativeHandle()), sel("windowNumber")), objc.ID(0), 0, 1, float32(1))
}

// pull drags the list of c past its top by touchpad, holds, and lets go, in
// the steps the reference takes.
func (b *board) pull(c scene.Cell) {
	step := time.NewTicker(16 * time.Millisecond)
	defer step.Stop()
	b.wheel(c, 0, 1)
	for range 20 {
		<-step.C
		b.wheel(c, 12, 2)
	}
	for range 6 {
		<-step.C
		b.wheel(c, 0, 2)
	}
	<-step.C
	b.wheel(c, 0, 4)
}

// wheel gives the window's view a step of a touchpad's scroll over c.
func (b *board) wheel(c scene.Cell, by float64, phase int64) {
	b.win.Update(func() {
		type point struct{ X, Y float64 }
		type rect struct{ X, Y, W, H float64 }
		sel := objc.RegisterName
		ev := cgScroll(0, 0, 1, int32(by), 0, 0)
		cgSetInt(ev, 88, 1) // continuous
		cgSetInt(ev, 99, phase)
		cgSetFloat(ev, 96, by)
		// An event that is no window's has its place on the screen for its
		// place in the window: so it is given the one in the window.
		screens := objc.ID(objc.GetClass("NSScreen")).Send(sel("screens"))
		main := objc.Send[rect](screens.Send(sel("objectAtIndex:"), 0), sel("frame"))
		cgSetPlace(ev, point{float64(c.X + c.W/2), main.H - float64(b.scene.H) + float64(c.Y+c.H/2)})
		ns := objc.ID(objc.GetClass("NSEvent")).Send(sel("eventWithCGEvent:"), ev)
		objc.ID(b.win.NativeHandle()).Send(sel("firstResponder")).Send(sel("scrollWheel:"), ns)
		cfRelease(ev)
	})
}

// compose has the window's view take marked text, as an input method gives
// it: AppKit's own call, so that no input source of the user's changes.
func (b *board) compose() {
	sel := objc.RegisterName
	win := objc.ID(b.win.NativeHandle())
	str := objc.ID(objc.GetClass("NSString")).Send(sel("stringWithUTF8String:"), "ni hao")
	type span struct{ Location, Length uint }
	win.Send(sel("firstResponder")).Send(sel("setMarkedText:selectedRange:replacementRange:"), str, span{6, 0}, span{1<<63 - 1, 0})
}
