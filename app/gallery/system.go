package gallery

import (
	"image"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui/editor"
	"github.com/liustack/mywhale/theme"
)

// System is how a file shows: a picture drawn as large as the screen needs
// it, a PDF in PDFKit's view, Markdown, text, code, tables and archives as
// we draw them, what plays and the documents of Office and iWork in Quick
// Look's view, and what is none of these on a card of what the system knows
// of it. The documents lie on white paper, in the dark too; ours on a sheet
// of the appearance's.
func System(path string) Kind {
	load()
	name := filepath.Base(path)
	switch ext := strings.ToLower(filepath.Ext(path)); {
	case slices.Contains([]string{".png", ".jpg", ".jpeg", ".heic", ".heif", ".gif", ".webp", ".tiff", ".tif", ".bmp"}, ext):
		return pictures
	case ext == ".pdf":
		return pdfs
	case slices.Contains([]string{".md", ".markdown", ".mdown", ".mkd"}, ext):
		return markdowns
	case ext == ".csv" || ext == ".tsv":
		return tables
	case ext == ".zip":
		return archives
	case slices.Contains([]string{".mov", ".mp4", ".m4v"}, ext):
		return films
	case slices.Contains([]string{".mp3", ".m4a", ".wav", ".aac", ".aiff", ".aif", ".caf"}, ext):
		return sounds
	case slices.Contains([]string{".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".key", ".pages", ".numbers", ".rtf", ".rtfd"}, ext):
		return documents
	case slices.Contains([]string{".txt", ".text", ".log", ".json", ".yaml", ".yml", ".toml", ".ini", ".conf", ".env", ".xml", ".sql"}, ext) || editor.LanguageFor(name) != nil:
		return texts
	}
	return unknown
}

var (
	pictures  = Kind{Name: "picture", Measure: measured, Still: decoded1, Crop: cropPicture, Icon: iconOf}
	pdfs      = Kind{Name: "pdf", Measure: measurePDF, Place: column, Still: firstPage, Live: newPDF, Paper: true, Crop: cropPage, Icon: iconOf}
	documents = Kind{Name: "document", Still: thumbnail, Live: quickLook(true), Paper: true, Plain: true, Icon: iconOf}
	films     = Kind{Name: "film", Measure: measureFilm, Still: thumbnail, Live: newFilm, Icon: iconOf}
	sounds    = Kind{Name: "sound", Read: readSound, Icon: iconOf}
	markdowns = Kind{Name: "markdown", Read: readMarkdown, Still: thumbnail, Sheet: true, Icon: iconOf}
	texts     = Kind{Name: "text", Read: ReadText, Still: thumbnail, Sheet: true, Icon: iconOf}
	tables    = Kind{Name: "table", Read: readTable, Still: thumbnail, Sheet: true, Icon: iconOf}
	archives  = Kind{Name: "archive", Read: readArchive, Sheet: true, Icon: iconOf}
	unknown   = Kind{Name: "unknown", Read: readUnknown, Icon: iconOf}
)

// iconOf is the system's icon of a file, as Finder shows it.
func iconOf(path string, px int) (image.Image, error) {
	if _, icon := described(path, px); icon != nil {
		return icon, nil
	}
	return nil, errUnread
}

// measured reads how large a picture is from what its file says of it,
// without decoding it.
func measured(path string) (m Measure, err error) {
	if !ended(path) {
		return m, errWriting
	}
	load()
	pool(func() {
		src := imageFrom(fileURL(path), 0)
		if src == 0 {
			err = errUnread
			return
		}
		defer letGo(src)
		p := propsAt(src, 0, 0)
		if p == 0 {
			err = errUnread
			return
		}
		defer letGo(p)
		props := id(p)
		of := func(key string) float64 {
			n := props.Send(sel("objectForKey:"), str(key))
			if n == 0 {
				return 0
			}
			return objc.Send[float64](n, sel("doubleValue"))
		}
		w, h := of("PixelWidth"), of("PixelHeight")
		if w <= 0 || h <= 0 {
			err = errUnread
			return
		}
		across, down := of("DPIWidth"), of("DPIHeight")
		if across <= 0 {
			across = 72
		}
		if down <= 0 {
			down = across
		}
		if of("Orientation") >= 5 { // EXIF's 5 to 8 turn it a quarter
			w, h, across, down = h, w, down, across
		}
		m = Measure{W: float32(w * 72 / across), H: float32(h * 72 / down), Pixels: int(max(w, h)), Dots: image.Pt(int(w), int(h)), Clear: of("HasAlpha") != 0}
	})
	return m, err
}

// decoded1 is a picture as large as px on its longer side at most, decoded
// here and not as it first draws, the right way up.
func decoded1(path string, px int) (img image.Image, err error) {
	pool(func() {
		src := imageFrom(fileURL(path), 0)
		if src == 0 {
			err = errUnread
			return
		}
		defer letGo(src)
		options := class("NSMutableDictionary").Send(sel("dictionary"))
		yes := class("NSNumber").Send(sel("numberWithBool:"), true)
		for _, k := range []id{always, upright, decoded} {
			options.Send(sel("setObject:forKey:"), yes, k)
		}
		options.Send(sel("setObject:forKey:"), number(px), largest)
		cg := imageAt(src, 0, options)
		if cg == 0 {
			err = errUnread
			return
		}
		defer letGo(cg)
		if img = pixels(cg); img == nil {
			err = errUnread
		}
	})
	return img, err
}

// thumbWait is how long Quick Look may take over a thumbnail.
const thumbWait = 5 * time.Second

// thumbnail is Quick Look's picture of a file, as large as px on its longer
// side at most.
func thumbnail(path string, px int) (image.Image, error) {
	type result struct {
		img image.Image
		err error
	}
	got := make(chan result, 1)
	pool(func() {
		const thumbnail = 1 << 2 // QLThumbnailGenerationRequestRepresentationTypeThumbnail
		ask := class("QLThumbnailGenerationRequest").Send(sel("alloc")).Send(sel("initWithFileAtURL:size:scale:representationTypes:"),
			fileURL(path), size{float64(px), float64(px)}, float64(1), uint(thumbnail))
		defer ask.Send(sel("release"))
		done := objc.NewBlock(func(_ objc.Block, rep, fail id) {
			var r result
			if cg := uintptr(rep.Send(sel("CGImage"))); rep != 0 && cg != 0 {
				r.img = pixels(cg)
			}
			if r.img == nil {
				r.err = errUnread
			}
			got <- r
		})
		defer done.Release()
		class("QLThumbnailGenerator").Send(sel("sharedGenerator")).Send(sel("generateBestRepresentationForRequest:completionHandler:"), ask, done)
	})
	select {
	case r := <-got:
		return r.img, r.err
	case <-time.After(thumbWait):
		return nil, errUnread
	}
}

// nscolor is an NSColor of a color of the theme's, as it shows now.
func nscolor(c s.Color) id {
	return class("NSColor").Send(sel("colorWithSRGBRed:green:blue:alpha:"), float64(c.R)/255, float64(c.G)/255, float64(c.B)/255, float64(c.A)/255)
}

// light has a view of the system's draw as in the light appearance: a
// document is a white sheet, in the dark too.
func light(v id) {
	v.Send(sel("setAppearance:"), class("NSAppearance").Send(sel("appearanceNamed:"), str("NSAppearanceNameAqua")))
}

// lookView is Quick Look's view, of the documents and of what plays.
type lookView struct{ view id }

// quickLook makes Quick Look's views, which lie on white paper or on the
// stage itself.
func quickLook(paper bool) func(ground s.Color) Live {
	return func(ground s.Color) Live {
		v := class("QLPreviewView").Send(sel("alloc")).Send(sel("initWithFrame:style:"), rect{size: size{400, 300}}, 0) // QLPreviewViewStyleNormal
		v.Send(sel("setShouldCloseWithWindow:"), false)                                                                 // Close does, once
		light(v)
		// Quick Look paints nothing around a document: what shows there is
		// the view's own layer.
		v.Send(sel("setWantsLayer:"), true)
		under := ground
		if paper {
			under, _, _ = theme.Paper.Pair() // the same either way
		}
		v.Send(sel("layer")).Send(sel("setBackgroundColor:"), nscolor(under).Send(sel("CGColor")))
		return &lookView{v}
	}
}

func (l *lookView) NativeView() uintptr { return uintptr(l.view) }

func (l *lookView) Show(path string) error {
	l.view.Send(sel("setPreviewItem:"), fileURL(path))
	return nil
}

func (l *lookView) Clear() { l.view.Send(sel("setPreviewItem:"), id(0)) }

func (l *lookView) Close() {
	parted(l)
	l.view.Send(sel("close"))
	l.view.Send(sel("release"))
	l.view = 0
}

// described is what the system calls a file's kind, in the user's language,
// and its icon, px pixels on a side.
func described(path string, px int) (kind string, icon image.Image) {
	kind = kindOf(path)
	pool(func() {
		img := class("NSWorkspace").Send(sel("sharedWorkspace")).Send(sel("iconForFile:"), str(path))
		if img == 0 {
			return
		}
		r := rect{size: size{float64(px), float64(px)}}
		img.Send(sel("setSize:"), r.size)
		if cg := uintptr(img.Send(sel("CGImageForProposedRect:context:hints:"), unsafe.Pointer(&r), uintptr(0), uintptr(0))); cg != 0 {
			icon = pixels(cg)
		}
	})
	return kind, icon
}

// kindOf is what the system calls a file's kind, in the user's language.
func kindOf(path string) (kind string) {
	load()
	pool(func() {
		var v id
		if objc.Send[bool](fileURL(path), sel("getResourceValue:forKey:error:"), unsafe.Pointer(&v), str("NSURLLocalizedTypeDescriptionKey"), uintptr(0)) && v != 0 {
			kind = objc.Send[string](v, sel("UTF8String"))
		}
	})
	return kind
}
