package main

import "github.com/ebitengine/purego"

// Core Graphics' events, for what AppKit makes no event of its own for.
var (
	cgScroll   func(source uintptr, units, wheels uint32, by, across, third int32) uintptr
	cgSetInt   func(ev uintptr, field uint32, v int64)
	cgSetFloat func(ev uintptr, field uint32, v float64)
	cgSetPlace func(ev uintptr, at struct{ X, Y float64 })
	cfRelease  func(ref uintptr)
)

func init() {
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		panic(err)
	}
	purego.RegisterLibFunc(&cgScroll, cg, "CGEventCreateScrollWheelEvent2")
	purego.RegisterLibFunc(&cgSetInt, cg, "CGEventSetIntegerValueField")
	purego.RegisterLibFunc(&cgSetFloat, cg, "CGEventSetDoubleValueField")
	purego.RegisterLibFunc(&cgSetPlace, cg, "CGEventSetLocation")
	purego.RegisterLibFunc(&cfRelease, cg, "CFRelease")
}
