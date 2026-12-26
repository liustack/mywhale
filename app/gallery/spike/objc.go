//go:build darwin

package main

import (
	"fmt"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type id = objc.ID

type (
	point struct{ X, Y float64 }
	size  struct{ W, H float64 }
	rect  struct {
		point
		size
	}
)

var (
	names   = map[string]objc.SEL{}
	namesMu sync.Mutex
)

func sel(name string) objc.SEL {
	namesMu.Lock()
	defer namesMu.Unlock()
	s, ok := names[name]
	if !ok {
		s = objc.RegisterName(name)
		names[name] = s
	}
	return s
}

func class(name string) id { return id(objc.GetClass(name)) }

func str(s string) id { return class("NSString").Send(sel("stringWithUTF8String:"), s) }

func goStr(s id) string {
	if s == 0 {
		return ""
	}
	return objc.Send[string](s, sel("UTF8String"))
}

func className(o id) string {
	if o == 0 {
		return "nil"
	}
	return goStr(o.Send(sel("className")))
}

func is(o id, name string) bool {
	return o != 0 && objc.Send[bool](o, sel("isKindOfClass:"), class(name))
}

// Core Graphics, for the scroll events AppKit makes none of its own for. They
// go to this program's own queue only (NSApp sendEvent:): nothing is posted to
// the system, the pointer and the keyboard stay the user's.
var (
	cgScroll   func(source uintptr, units, wheels uint32, by, across, third int32) uintptr
	cgSetInt   func(ev uintptr, field uint32, v int64)
	cgSetFloat func(ev uintptr, field uint32, v float64)
	cgSetPlace func(ev uintptr, at point)
	cfRelease  func(ref uintptr)
	cgKey      func(source uintptr, code uint16, down bool) uintptr
)

var load = sync.OnceFunc(func() {
	open := func(name string) uintptr {
		h, err := purego.Dlopen("/System/Library/Frameworks/"+name, purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			panic(fmt.Sprintf("spike: %v", err))
		}
		return h
	}
	for _, f := range []string{"AppKit.framework/AppKit", "PDFKit.framework/PDFKit", "Quartz.framework/Quartz", "QuickLookUI.framework/QuickLookUI"} {
		open(f)
	}
	cg := open("CoreGraphics.framework/CoreGraphics")
	purego.RegisterLibFunc(&cgScroll, cg, "CGEventCreateScrollWheelEvent2")
	purego.RegisterLibFunc(&cgSetInt, cg, "CGEventSetIntegerValueField")
	purego.RegisterLibFunc(&cgSetFloat, cg, "CGEventSetDoubleValueField")
	purego.RegisterLibFunc(&cgSetPlace, cg, "CGEventSetLocation")
	purego.RegisterLibFunc(&cfRelease, cg, "CFRelease")
	purego.RegisterLibFunc(&cgKey, cg, "CGEventCreateKeyboardEvent")
})

var windowLevel func(key int32) int32

// desktopLevel is the level of the desktop's picture.
func desktopLevel() int {
	if windowLevel == nil {
		purego.RegisterLibFunc(&windowLevel, purego.RTLD_DEFAULT, "CGWindowLevelForKey")
	}
	return int(windowLevel(2)) // kCGDesktopWindowLevelKey
}

// view is a view of the system's, for ui.NativeView.
type view struct{ h id }

func (v *view) NativeView() uintptr { return uintptr(v.h) }

func color(r, g, b float64) id {
	return class("NSColor").Send(sel("colorWithSRGBRed:green:blue:alpha:"), r, g, b, 1.0)
}

// awake has the web views in v draw in a window out of sight, and counts them.
func awake(v id) int {
	n := 0
	if is(v, "WKWebView") && objc.Send[bool](v, sel("respondsToSelector:"), sel("_setWindowOcclusionDetectionEnabled:")) {
		v.Send(sel("_setWindowOcclusionDetectionEnabled:"), false)
		n++
	}
	subs := v.Send(sel("subviews"))
	for i := range objc.Send[uint](subs, sel("count")) {
		n += awake(subs.Send(sel("objectAtIndex:"), i))
	}
	return n
}
