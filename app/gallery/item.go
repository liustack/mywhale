package gallery

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ebitengine/purego/objc"
)

// kind is which of the system's views shows a file.
type kind string

const (
	image kind = "image" // NSImageView in an NSScrollView
	paper kind = "paper" // PDFView
	film  kind = "film"  // AVPlayerView
	other kind = "other" // QLPreviewView: documents, tables, slides, text
)

func kindOf(path string) kind {
	switch ext := strings.ToLower(filepath.Ext(path)); {
	case slices.Contains([]string{".png", ".jpg", ".jpeg", ".heic", ".webp", ".tiff", ".tif", ".bmp"}, ext):
		return image
	case ext == ".pdf":
		return paper
	case slices.Contains([]string{".mov", ".mp4", ".m4v"}, ext):
		return film
	}
	return other
}

// item is a file of the gallery, and what is read of it while it is near the
// page that shows. NSPageController slides pictures of the pages, which it
// takes of views it prepares that instant, and most of the system's views draw
// blank then: still is a picture made ahead that stands in for them.
type item struct {
	path  string
	kind  kind
	asked bool // the still is being made, or was
	still id   // an NSImage, 0 while there is none
	doc   id   // a PDFDocument
}

func (it *item) gone() bool {
	_, err := os.Stat(it.path)
	return err != nil
}

func (it *item) drop() {
	it.still.Send(sel("release"))
	it.doc.Send(sel("release"))
	it.still, it.doc, it.asked = 0, 0, false
}

// pages reads the PDF, whose pages are only drawn as they show.
func (it *item) pages() id {
	if it.doc == 0 {
		it.doc = class("PDFDocument").Send(sel("alloc")).Send(sel("initWithURL:"), fileURL(it.path))
	}
	return it.doc
}

// asks has the still of a file made away from the main thread, at most pixels
// wide or tall, and gives it, 0 when there is none, to then on any thread. A
// PDF needs none: it draws its pages at once (page.papers).
func (it *item) asks(pixels float64, then func(still id)) {
	path := it.path
	switch it.kind {
	case image:
		go pool(func() { then(shrunk(path, pixels)) })
	case film:
		go pool(func() { then(frame(path, start)) })
	case other:
		pool(func() {
			const thumbnail = 1 << 2 // QLThumbnailGenerationRequestRepresentationTypeThumbnail
			ask := class("QLThumbnailGenerationRequest").Send(sel("alloc")).Send(sel("initWithFileAtURL:size:scale:representationTypes:"),
				fileURL(path), size{pixels / 2, pixels / 2}, float64(2), uint(thumbnail))
			defer ask.Send(sel("release"))
			done := objc.NewBlock(func(_ objc.Block, got, _ id) { then(got.Send(sel("NSImage")).Send(sel("retain"))) })
			defer done.Release()
			class("QLThumbnailGenerator").Send(sel("sharedGenerator")).Send(sel("generateBestRepresentationForRequest:completionHandler:"), ask, done)
		})
	default:
		then(0)
	}
}

// shrunk reads a picture no larger than the screen needs, decoded here and not
// as the page first draws.
func shrunk(path string, pixels float64) id {
	src := imageFrom(fileURL(path), 0)
	if src == 0 {
		return 0
	}
	defer letGo(src)
	options := class("NSMutableDictionary").Send(sel("dictionary"))
	yes := class("NSNumber").Send(sel("numberWithBool:"), true)
	for _, k := range []id{always, upright, decoded} {
		options.Send(sel("setObject:forKey:"), yes, k)
	}
	options.Send(sel("setObject:forKey:"), number(int(pixels)), most)
	return picture(imageAt(src, 0, options))
}

// start is the time a film starts at.
var start = moment{Scale: 1, Flags: 1} // kCMTimeFlags_Valid

// frame is what a film shows at a time.
func frame(path string, at moment) id {
	asset := class("AVURLAsset").Send(sel("assetWithURL:"), fileURL(path))
	g := class("AVAssetImageGenerator").Send(sel("assetImageGeneratorWithAsset:"), asset)
	g.Send(sel("setAppliesPreferredTrackTransform:"), true)
	return picture(objc.Send[uintptr](g, sel("copyCGImageAtTime:actualTime:error:"), at, uintptr(0), uintptr(0)))
}
