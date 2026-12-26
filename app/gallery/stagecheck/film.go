//go:build darwin

package main

import (
	"archive/zip"
	"bufio"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/ebitengine/purego/objc"
)

// films are how many times each file is opened, turned and closed on film
// (-times).
var films = 20

// filmKinds films the gallery opening, turning and closing files of a set
// again and again, and judges every frame (judge.go): pictures, or the
// files we draw and what plays. Only the frames of what failed stay, as
// pictures.
func (ck *check) filmKinds(recorder, set string) {
	dir, err := os.MkdirTemp("", "stagecheck-"+set)
	if err != nil {
		ck.report["error"] = err.Error()
		return
	}
	defer os.RemoveAll(dir)
	write := pictures
	switch set {
	case "ours":
		write = ours
	case "papers":
		write = func(dir string) ([]string, error) { return papers(dir, ck.paths) }
	}
	paths, err := write(dir)
	if err != nil {
		ck.report["error"] = err.Error()
		return
	}
	results := map[string][]verdict{}
	failed := map[string]int{}
	for n := range films {
		i := n % len(paths)
		name := filepath.Base(paths[i])
		way, key := 1, uint16(124)
		if i == len(paths)-1 {
			way, key = -1, 123
		}
		for _, step := range []struct {
			what string
			act  func()
			wait time.Duration
			turn bool
		}{
			{"open", func() { ck.ui(func() { ck.v.Show(paths, i, nil) }) }, 900 * time.Millisecond, false},
			{"turn", func() { ck.press(key, "") }, 1100 * time.Millisecond, true},
			{"close", func() { ck.press(53, "\x1b") }, 700 * time.Millisecond, false},
		} {
			at := filepath.Join(ck.out, fmt.Sprintf("%s-%02d-%s", step.what, n, name))
			mark(step.what + " " + name)
			if err := ck.record(recorder, at, step.wait, step.act); err != nil {
				ck.report["error"] = err.Error()
				return
			}
			var v verdict
			switch {
			case step.turn:
				v, err = judgeTurn(at)
			default:
				v, err = judgeStill(at, step.what == "open")
			}
			if err != nil {
				v.Failures = append(v.Failures, err.Error())
			}
			key := step.what + " " + filepath.Ext(name)
			if step.turn {
				key = fmt.Sprintf("turn %s to %s", filepath.Ext(name), filepath.Ext(paths[i+way]))
			}
			results[key] = append(results[key], v)
			if len(v.Failures) > 0 {
				failed[key]++
			}
			if step.what == "open" && n < len(paths) {
				keepLast(at, filepath.Join(ck.out, "look-"+name+".png"))
			}
			if step.what == "open" && filepath.Ext(name) == ".pdf" {
				off := ck.pageOff()
				k := "first page off its still, " + name
				was, _ := ck.report[k].(float64)
				ck.report[k] = max(was, off)
			}
			clean(at)
			time.Sleep(200 * time.Millisecond)
		}
	}
	sum := map[string]any{}
	for k, vs := range results {
		frames, late := 0, 0
		var why []string
		for _, v := range vs {
			frames += v.Frames
			late += v.Late
			if len(v.Failures) > 0 && len(why) < 3 {
				why = append(why, v.Failures[0])
			}
		}
		sum[k] = map[string]any{"times": len(vs), "failed": failed[k], "frames": frames, "frames the file came after the stage": late, "first failures": why}
	}
	ck.report["film of "+set] = sum
}

// record films the window while act runs, for as long as wait after it.
func (ck *check) record(recorder, dir string, wait time.Duration, act func()) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var n int
	onMain(func() { n = objc.Send[int](ck.nswin(), sel("windowNumber")) })
	cmd := exec.Command(recorder, strconv.Itoa(n), fmt.Sprintf("%.2f", (wait+300*time.Millisecond).Seconds()), dir)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	line := bufio.NewScanner(out)
	if !line.Scan() || line.Text() != "rolling" {
		cmd.Wait()
		return fmt.Errorf("the recorder did not start")
	}
	time.Sleep(150 * time.Millisecond)
	act()
	for line.Scan() {
	}
	return cmd.Wait()
}

// clean lets go of the frames of a step, but for the pictures of those that
// failed; the folder goes if nothing is left.
func clean(dir string) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.raw"))
	for _, f := range files {
		os.Remove(f)
	}
	os.Remove(dir) // only if empty
}

// pictures writes the pictures the film opens: a photo of the system's, a
// chart, a picture one sees through, and a small one.
func pictures(dir string) ([]string, error) {
	photo := filepath.Join(dir, "photo.heic")
	if err := os.Symlink("/System/Library/Desktop Pictures/Mac Blue.heic", photo); err != nil {
		return nil, err
	}
	// paint makes a picture of what each pixel is, as red, green, blue and
	// how much of it shows.
	paint := func(w, h int, px func(x, y int) [4]uint8) *image.NRGBA {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				c := px(x, y)
				copy(img.Pix[img.PixOffset(x, y):], c[:])
			}
		}
		return img
	}
	chart := paint(1600, 1000, func(x, y int) [4]uint8 {
		if i := (x - 100) / 180; x >= 100 && i < 8 && (x-100)%180 < 120 && y < 900 && y >= 900-i*100-100 {
			return [4]uint8{uint8(40 + i*25), 90, 200, 255}
		}
		return [4]uint8{250, 250, 250, 255}
	})
	see := paint(800, 800, func(x, y int) [4]uint8 {
		if dx, dy := x-400, y-400; dx*dx+dy*dy < 300*300 {
			return [4]uint8{230, 80, 60, 255}
		}
		return [4]uint8{}
	})
	small := paint(320, 240, func(x, y int) [4]uint8 { return [4]uint8{60, 160, 90, 255} })
	out := []string{photo}
	for _, p := range []struct {
		name string
		img  image.Image
	}{{"chart.png", chart}, {"clear.png", see}, {"small.jpg", small}} {
		path := filepath.Join(dir, p.name)
		f, err := os.Create(path)
		if err != nil {
			return nil, err
		}
		if filepath.Ext(p.name) == ".jpg" {
			err = jpeg.Encode(f, p.img, &jpeg.Options{Quality: 90})
		} else {
			err = png.Encode(f, p.img)
		}
		f.Close()
		if err != nil {
			return nil, err
		}
		out = append(out, path)
	}
	return out, nil
}

// ours writes the files we draw, and links to a video and a sound of the
// system's.
func ours(dir string) ([]string, error) {
	var out []string
	for _, f := range []struct{ name, body string }{
		{"notes.md", "# Release notes\n\nThe gallery shows **Markdown** as a chat does.\n\n| Kind | Drawn by |\n|---|---|\n| Markdown | mygo |\n| Tables | mygo |\n\n```go\nfunc main() {}\n```\n"},
		{"runs.csv", "run,seconds,passed\n1,12.5,yes\n2,13.1,yes\n3,11.9,no\n"},
		{"main.go", "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"hello\")\n}\n"},
		{"thing.xyz", "?"},
		{"page.html", "<!doctype html><title>Page</title><h1>Hello</h1>"},
	} {
		p := filepath.Join(dir, f.name)
		if err := os.WriteFile(p, []byte(f.body), 0o644); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	zp := filepath.Join(dir, "bundle.zip")
	zf, err := os.Create(zp)
	if err != nil {
		return nil, err
	}
	z := zip.NewWriter(zf)
	for _, name := range []string{"docs/report.md", "docs/img/one.png", "readme.txt"} {
		w, err := z.Create(name)
		if err != nil {
			return nil, err
		}
		w.Write([]byte("hello"))
	}
	z.Close()
	zf.Close()
	out = append(out, zp)
	for name, to := range map[string]string{
		"film.mov":   "/System/Library/CoreServices/NotificationCenter.app/Contents/Resources/mac_widgets-edu_full.mov",
		"glass.aiff": "/System/Library/Sounds/Glass.aiff",
	} {
		p := filepath.Join(dir, name)
		if err := os.Symlink(to, p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// papers writes the documents the system's views show: a PDF of one page
// lying on its side, the demo's PDF of eight, and a Word document.
func papers(dir string, exhibit []string) ([]string, error) {
	one := filepath.Join(dir, "poster.pdf")
	if err := os.WriteFile(one, onePage("Quarterly numbers", 792, 612), 0o644); err != nil {
		return nil, err
	}
	out := []string{one}
	for _, p := range exhibit {
		if filepath.Ext(p) == ".pdf" {
			out = append(out, p)
			break
		}
	}
	text := filepath.Join(dir, "letter.html")
	if err := os.WriteFile(text, []byte("<h1>Letter</h1><p>The gallery lays a Word document on white paper.</p><p>Second paragraph.</p>"), 0o644); err != nil {
		return nil, err
	}
	doc := filepath.Join(dir, "letter.docx")
	if err := exec.Command("textutil", "-convert", "docx", "-output", doc, text).Run(); err != nil {
		return nil, err
	}
	return append(out, doc), nil
}

// onePage is a PDF of one page, w by h points, with a title on it.
func onePage(title string, w, h int) []byte {
	content := fmt.Sprintf("BT /F1 36 Tf 72 %d Td (%s) Tj ET\n0.2 0.4 0.8 rg 72 72 %d %d re f\n", h-108, title, w-144, h-252)
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>", w, h),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content),
	}
	var b []byte
	b = append(b, "%PDF-1.4\n"...)
	starts := make([]int, len(objects))
	for i, o := range objects {
		starts[i] = len(b)
		b = fmt.Appendf(b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	table := len(b)
	b = fmt.Appendf(b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, at := range starts {
		b = fmt.Appendf(b, "%010d 00000 n \n", at)
	}
	return fmt.Appendf(b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, table)
}

// pageOff is how far, in points, PDFKit drew the first page of the PDF that
// shows from where its still lay: at the top of the view, as wide as it.
// The most of its four sides.
func (ck *check) pageOff() float64 {
	off := -1.0
	onMain(func() {
		var pdf id
		var walk func(v id)
		walk = func(v id) {
			if pdf != 0 {
				return
			}
			if objc.Send[bool](v, sel("isKindOfClass:"), class("PDFView")) && v.Send(sel("window")) != 0 && !objc.Send[bool](v, sel("isHiddenOrHasHiddenAncestor")) && v.Send(sel("document")) != 0 {
				// the one in sight: the next one waits beside the window
				f := objc.Send[rect](v, sel("convertRect:toView:"), objc.Send[rect](v, sel("bounds")), id(0))
				if f.X >= 0 && f.X < width {
					pdf = v
					return
				}
			}
			subs := v.Send(sel("subviews"))
			for i := range objc.Send[uint](subs, sel("count")) {
				walk(subs.Send(sel("objectAtIndex:"), i))
			}
		}
		walk(ck.nswin().Send(sel("contentView")))
		if pdf == 0 {
			return
		}
		page := pdf.Send(sel("document")).Send(sel("pageAtIndex:"), 0)
		in := objc.Send[rect](pdf, sel("convertRect:fromPage:"), objc.Send[rect](page, sel("boundsForBox:"), 1), page)
		b := objc.Send[rect](pdf, sel("bounds"))
		w, h := objc.Send[rect](page, sel("boundsForBox:"), 1).W, objc.Send[rect](page, sel("boundsForBox:"), 1).H
		if r := objc.Send[int](page, sel("rotation")); r%180 != 0 {
			w, h = h, w
		}
		want := rect{X: 0, Y: b.H - b.W*h/w, W: b.W, H: b.W * h / w}
		off = max(math.Abs(in.X-want.X), math.Abs(in.Y+in.H-(want.Y+want.H)), math.Abs(in.W-want.W), math.Abs(in.H-want.H))
		log.Printf("stagecheck: the PDF's view is %+v, its scale %v, its first page %+v", b, objc.Send[float64](pdf, sel("scaleFactor")), in)
	})
	return off
}
