package gallery

import (
	"fmt"
	"image"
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

var (
	imageAt    func(src uintptr, i uint, options id) uintptr
	imageFrom  func(url, options id) uintptr
	propsAt    func(src uintptr, i uint, options id) uintptr
	letGo      func(ref uintptr)
	wide, tall func(image uintptr) uint
)

var frameworks = []string{
	"AppKit.framework/AppKit", "PDFKit.framework/PDFKit", "Quartz.framework/Quartz", "QuickLookThumbnailing.framework/QuickLookThumbnailing", "AVFoundation.framework/AVFoundation",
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
	cf, cg, io := open("CoreFoundation.framework/CoreFoundation"), open("CoreGraphics.framework/CoreGraphics"), open("ImageIO.framework/ImageIO")
	purego.RegisterLibFunc(&letGo, cf, "CFRelease")
	purego.RegisterLibFunc(&wide, cg, "CGImageGetWidth")
	purego.RegisterLibFunc(&tall, cg, "CGImageGetHeight")
	purego.RegisterLibFunc(&imageFrom, io, "CGImageSourceCreateWithURL")
	purego.RegisterLibFunc(&imageAt, io, "CGImageSourceCreateThumbnailAtIndex")
	purego.RegisterLibFunc(&propsAt, io, "CGImageSourceCopyPropertiesAtIndex")
	for name, s := range map[string]*id{
		"kCGImageSourceCreateThumbnailFromImageAlways": &always, "kCGImageSourceCreateThumbnailWithTransform": &upright,
		"kCGImageSourceShouldCacheImmediately": &decoded, "kCGImageSourceThumbnailMaxPixelSize": &largest,
	} {
		p, err := purego.Dlsym(io, name)
		if err != nil {
			panic(fmt.Sprintf("gallery: %v", err))
		}
		*s = **(**id)(unsafe.Pointer(&p))
	}
	purego.RegisterLibFunc(&bitmapContext, cg, "CGBitmapContextCreate")
	purego.RegisterLibFunc(&drawImage, cg, "CGContextDrawImage")
	purego.RegisterLibFunc(&scaleContext, cg, "CGContextScaleCTM")
	purego.RegisterLibFunc(&namedSpace, cg, "CGColorSpaceCreateWithName")
	for name, s := range map[string]*id{"kCGColorSpaceSRGB": &srgb} {
		p, err := purego.Dlsym(cg, name)
		if err != nil {
			panic(fmt.Sprintf("gallery: %v", err))
		}
		*s = **(**id)(unsafe.Pointer(&p))
	}
})

// What draws a CGImage into pixels of Go's.
var (
	bitmapContext func(data *uint8, w, h, bits, stride uint, space uintptr, info uint32) uintptr
	drawImage     func(ctx uintptr, r rect, image uintptr)
	namedSpace    func(name id) uintptr
	scaleContext  func(ctx uintptr, x, y float64)
	srgb          id
)

// RGBA in that order, as image.RGBA has it.
const premultipliedLast, bigEndian = 1, 4 << 12

// pixels draws a CGImage into an image of Go's, in sRGB.
func pixels(cg uintptr) image.Image {
	w, h := wide(cg), tall(cg)
	if w == 0 || h == 0 {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	space := namedSpace(srgb)
	defer letGo(space)
	ctx := bitmapContext(&img.Pix[0], w, h, 8, uint(img.Stride), space, premultipliedLast|bigEndian)
	if ctx == 0 {
		return nil
	}
	defer letGo(ctx)
	drawImage(ctx, rect{size: size{float64(w), float64(h)}}, cg)
	return img
}

// The names ImageIO takes its options by.
var always, upright, decoded, largest id
