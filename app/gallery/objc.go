package gallery

import (
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type id = objc.ID

// The structs AppKit passes by value.
type (
	point struct{ X, Y float64 }
	size  struct{ W, H float64 }
	rect  struct {
		point
		size
	}
	// moment is CMTime.
	moment struct {
		Value int64
		Scale int32
		Flags uint32
		Epoch int64
	}
)

// NSViewWidthSizable and NSViewHeightSizable.
const fills = 2 | 16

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

func number(n int) id { return class("NSNumber").Send(sel("numberWithInteger:"), n) }

func fileURL(path string) id { return class("NSURL").Send(sel("fileURLWithPath:"), str(path)) }

// framed makes a view of a class, which the caller owns.
func framed(name string, r rect) id {
	return class(name).Send(sel("alloc")).Send(sel("initWithFrame:"), r)
}

func bounds(view id) rect { return objc.Send[rect](view, sel("bounds")) }

func place(view id, r rect) { view.Send(sel("setFrame:"), r) }

// is reports whether o is of a class, or of one made from it.
func is(o id, name string) bool {
	return o != 0 && objc.Send[bool](o, sel("isKindOfClass:"), class(name))
}

// pool runs fn, and lets go of what AppKit made along the way. A pool is its
// thread's: the goroutine stays on the one it opened it on.
func pool(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p := class("NSAutoreleasePool").Send(sel("alloc")).Send(sel("init"))
	defer p.Send(sel("drain"))
	fn()
}

// super is objc_super. AppKit watches some of the views (KVO), which makes a
// class of its own of theirs: what is above ours is found by name, not from
// the view's class.
type super struct{ self, above id }

func above(self id, name string) *super {
	return &super{self, id(objc.GetClass(name).SuperClass())}
}

var (
	superSize   func(s *super, cmd objc.SEL, was size)
	superRect   func(s *super, cmd objc.SEL, r rect) rect
	superPoint  func(s *super, cmd objc.SEL, p point) id
	imageAt     func(src uintptr, i uint, options id) uintptr
	imageFrom   func(url, options id) uintptr
	letGo       func(ref uintptr)
	wide, tall  func(image uintptr) uint
	pixelsImage func(pixels uintptr, options id, out *uintptr) int32
)

var frameworks = []string{
	"AppKit.framework/AppKit", "PDFKit.framework/PDFKit", "AVFoundation.framework/AVFoundation", "AVKit.framework/AVKit",
	"Quartz.framework/Quartz", "QuickLookThumbnailing.framework/QuickLookThumbnailing",
}

// load opens what the gallery is put together from, the first time one opens:
// an app that never opens one never pays for it.
var load = sync.OnceFunc(func() {
	open := func(name string) uintptr {
		h, err := purego.Dlopen("/System/Library/Frameworks/"+name, purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			panic(fmt.Sprintf("gallery: %v", err)) // part of every macOS we run on
		}
		return h
	}
	for _, f := range frameworks {
		open(f)
	}
	purego.RegisterLibFunc(&superSize, purego.RTLD_DEFAULT, "objc_msgSendSuper")
	purego.RegisterLibFunc(&superRect, purego.RTLD_DEFAULT, "objc_msgSendSuper")
	purego.RegisterLibFunc(&superPoint, purego.RTLD_DEFAULT, "objc_msgSendSuper")
	cf, cg, io := open("CoreFoundation.framework/CoreFoundation"), open("CoreGraphics.framework/CoreGraphics"), open("ImageIO.framework/ImageIO")
	purego.RegisterLibFunc(&letGo, cf, "CFRelease")
	purego.RegisterLibFunc(&wide, cg, "CGImageGetWidth")
	purego.RegisterLibFunc(&tall, cg, "CGImageGetHeight")
	purego.RegisterLibFunc(&imageFrom, io, "CGImageSourceCreateWithURL")
	purego.RegisterLibFunc(&imageAt, io, "CGImageSourceCreateThumbnailAtIndex")
	purego.RegisterLibFunc(&pixelsImage, open("VideoToolbox.framework/VideoToolbox"), "VTCreateCGImageFromCVPixelBuffer")
	for name, s := range map[string]*id{
		"kCGImageSourceCreateThumbnailFromImageAlways": &always, "kCGImageSourceCreateThumbnailWithTransform": &upright,
		"kCGImageSourceShouldCacheImmediately": &decoded, "kCGImageSourceThumbnailMaxPixelSize": &most,
	} {
		p, err := purego.Dlsym(io, name)
		if err != nil {
			panic(fmt.Sprintf("gallery: %v", err))
		}
		*s = **(**id)(unsafe.Pointer(&p))
	}
	classes()
})

// The names ImageIO takes its options by.
var always, upright, decoded, most id

// picture makes an NSImage of a CGImage, which it lets go of. A 0 stays 0.
func picture(cg uintptr) id {
	if cg == 0 {
		return 0
	}
	defer letGo(cg)
	return class("NSImage").Send(sel("alloc")).Send(sel("initWithCGImage:size:"), cg, size{float64(wide(cg)), float64(tall(cg))})
}
