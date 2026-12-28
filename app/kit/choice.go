package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Choice 是一块能选的字，选中一段就能拿来说。Beside 之后才能用。
type Choice struct {
	// Chosen 报告选中了东西没有，读它的跟着变。Point 给出选中的是哪几处，分不清就是 false。
	Chosen func() bool
	Point  func() ([]Pointed, bool)
	// Can 报告有没有谁可说，Put 把一处放到输入框上面。
	Can func() bool
	Put func(Pointed)
	// Anew 在可能选了别的时候叫，Foot 是底下被盖住多高，都可以是 nil。
	Anew func()
	Foot func() float32

	used   *ui.Signal[bool] // 已经在输入框上面了
	unsure *ui.Signal[bool] // 分不清是哪一处
}

// Beside 画 content，选中一段、松开鼠标以后，在松开的地方浮出「说说这里」。
func (ch *Choice) Beside(content func()) {
	fill := s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0))
	ch.used, ch.unsure = ui.NewSignal(false), ui.NewSignal(false)
	at, held := ui.NewSignal(ui.Point{}), ui.NewSignal(false)
	box := ui.Box().Style(fill, s.Position(s.Relative))
	size := box.Size()
	box.Children(func() {
		let := func(x, y float32) {
			at.Set(ui.Point{X: x, Y: y})
			held.Set(false)
		}
		ui.Column().Style(fill).ObserveInput(func(ev ui.InputEvent) {
			switch {
			case ev.Kind == ui.InputKeyDown:
				ch.Again()
			case ev.Button != 0: // 右键不改选中的
			case ev.Kind == ui.InputPointerDown:
				held.Set(true)
				ch.Again()
			case ev.Kind == ui.InputPointerUp:
				let(ev.X, ev.Y)
			}
		}).OnPointerMove(func(x, y float32) {
			if held.Peek() { // 在这块外面松开的，看不到松开，回来了才知道
				let(x, y)
			}
		}).Children(content)
		ui.Show(func() bool { return ch.Chosen() && !held.Get() && !ch.used.Get() && ch.Can() }, func() {
			b := ui.Box()
			own := b.Size()
			b.Style(s.Position(s.Absolute),
				s.Left(func() s.Length { return s.Px(inside(at.Get().X, own.Get().Width, size.Get().Width)) }),
				s.Top(func() s.Length {
					return s.Px(inside(at.Get().Y+theme.MD, own.Get().Height, size.Get().Height-gap(ch.Foot)))
				}))
			b.Children(func() {
				ui.Show(ch.unsure.Get, func() { PointNote(locales.PointUnsure()) }, func() { PointButton(ch.Do) })
			})
		})
	})
}

// inside 让 long 长的一样东西从 at 起，又不出 all。
func inside(at, long, all float32) float32 {
	return max(min(at, all-long-theme.SM), theme.SM)
}

// Do 把选中的放到输入框上面，分不清是哪一处就说。
func (ch *Choice) Do() {
	all, ok := ch.Point()
	if !ok {
		ch.unsure.Set(true)
		return
	}
	ch.used.Set(true)
	for _, p := range all {
		ch.Put(p)
	}
}

// Seen 说选中的是回来看的那一处，不是新选的。
func (ch *Choice) Seen() {
	if ch.used != nil {
		ch.used.Set(true)
	}
}

// Ready 报告选中了一段还没说的，读它的跟着变。
func (ch *Choice) Ready() bool { return ch.used != nil && ch.Chosen() && !ch.used.Get() }

// Again 说可能选了别的：选中的又能说了。
func (ch *Choice) Again() {
	if ch.Anew != nil {
		ch.Anew()
	}
	ch.used.Set(false)
	ch.unsure.Set(false)
}
