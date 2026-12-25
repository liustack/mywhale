// Package textview shows the system's own text view inside a mygo window: the
// smallest thing that works, to judge what embedding one is worth. It is
// AppKit's NSTextView in its scroll view, with the caret, the selection, the
// input methods, undo, the services and the context menu the system gives it.
package textview

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/style"

	_ "github.com/egoist/mygo/native" // lets windows show views of the platform
)

// View is a text view of several lines. It shows with ui.NativeView. Its
// methods are for the main thread, as mygo's view functions and handlers are.
type View struct {
	scroll, text objc.ID
}

type (
	rect struct{ X, Y, W, H float64 }
	// Span is a range of UTF-16 units, as AppKit counts text.
	Span struct{ Location, Length uint }
)

var sel = objc.RegisterName

func class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }

func str(s string) objc.ID { return class("NSString").Send(sel("stringWithUTF8String:"), s) }

// New makes a view that holds text, set in the system's font.
func New(text string, points float32, color style.Color) *View {
	scroll := class("NSTextView").Send(sel("scrollableTextView")).Send(sel("retain"))
	scroll.Send(sel("setDrawsBackground:"), false)
	v := &View{scroll: scroll, text: scroll.Send(sel("documentView"))}
	v.text.Send(sel("setDrawsBackground:"), false)
	v.text.Send(sel("setRichText:"), false)
	v.text.Send(sel("setAllowsUndo:"), true)
	v.text.Send(sel("setFont:"), class("NSFont").Send(sel("systemFontOfSize:"), float64(points)))
	v.SetColor(color)
	v.SetText(text)
	return v
}

// NativeView is the scroll view, for ui.NativeView.
func (v *View) NativeView() uintptr { return uintptr(v.scroll) }

// Close lets go of the view, once no window shows it.
func (v *View) Close() {
	v.scroll.Send(sel("release"))
	v.scroll, v.text = 0, 0
}

// SetColor colors the text.
func (v *View) SetColor(c style.Color) {
	part := func(b uint8) float64 { return float64(b) / 255 }
	v.text.Send(sel("setTextColor:"), class("NSColor").Send(sel("colorWithSRGBRed:green:blue:alpha:"), part(c.R), part(c.G), part(c.B), float64(1)))
}

// Text returns what it holds.
func (v *View) Text() string {
	return objc.Send[string](v.text.Send(sel("string")), sel("UTF8String"))
}

// SetText replaces what it holds.
func (v *View) SetText(s string) { v.text.Send(sel("setString:"), str(s)) }

// Focus gives it the keyboard.
func (v *View) Focus() {
	v.scroll.Send(sel("window")).Send(sel("makeFirstResponder:"), v.text)
}

// Select selects part of the text, or puts the caret there.
func (v *View) Select(at Span) { v.text.Send(sel("setSelectedRange:"), at) }

// All is the whole text.
func (v *View) All() Span {
	return Span{0, objc.Send[uint](v.text.Send(sel("string")), sel("length"))}
}

// Height is how tall the text is, laid out as wide as the view shows now: an
// element that grows with its text takes it.
func (v *View) Height() float32 {
	layout, box := v.text.Send(sel("layoutManager")), v.text.Send(sel("textContainer"))
	layout.Send(sel("ensureLayoutForTextContainer:"), box)
	return float32(objc.Send[rect](layout, sel("usedRectForTextContainer:"), box).H)
}
