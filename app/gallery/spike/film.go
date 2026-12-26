//go:build darwin

package main

import (
	"bufio"
	"fmt"
	stdimage "image"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"
)

// film: as the pages slide, does the view of the system's move in the frame
// mygo's paint moves? Pictures of the window are taken while the pages slide
// at a steady speed: one a frame late would be as far off as the pages go in
// a frame, in every picture taken while they move.
func (sp *spike) film() {
	res := map[string]any{}
	onMain(func() {
		sp.ql.h.Send(sel("setWantsLayer:"), true)
		sp.ql.h.Send(sel("layer")).Send(sel("setBackgroundColor:"), objc.Send[uintptr](color(0, 1, 0), sel("CGColor")))
	})
	const slide = 3 * time.Second // across a page: 300 points a second
	for wi, way := range []struct{ from, to int }{{0, 1}, {1, 0}} {
		sp.turnTo(way.from)
		go_ := func() {
			sp.onUI(func() { sp.x.Animate(float32(-way.to*width), ui.Animation{Duration: slide, Ease: ui.Linear}) })
		}
		name := fmt.Sprintf("page %d to %d", way.from, way.to)
		if sp.recorder != "" {
			res[name] = sp.record(fmt.Sprintf("frames-%d", wi), slide, go_)
			continue
		}
		go_()
		start := time.Now()
		var rows []string
		for i := 0; time.Since(start) < slide-300*time.Millisecond; i++ {
			img, path, err := sp.shot(fmt.Sprintf("film-%d-%02d", wi, i))
			if err != nil {
				rows = append(rows, err.Error())
				break
			}
			rows = append(rows, fmt.Sprintf("%5dms %s %s", time.Since(start).Milliseconds(), edges(img), path))
		}
		time.Sleep(slide - time.Since(start) + 200*time.Millisecond)
		res[name] = rows
	}
	sp.report["4 same frame"] = res
}

// record films every frame of the window while the pages slide, and tells
// how far apart the PDF view and mygo's bar are in each.
func (sp *spike) record(name string, slide time.Duration, start func()) any {
	dir := filepath.Join(sp.out, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err.Error()
	}
	var n int
	onMain(func() { n = objc.Send[int](sp.nswin(), sel("windowNumber")) })
	cmd := exec.Command(sp.recorder, fmt.Sprint(n), fmt.Sprintf("%.1f", (slide+time.Second).Seconds()), dir)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err.Error()
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return err.Error()
	}
	line := bufio.NewScanner(out)
	if !line.Scan() || line.Text() != "rolling" {
		cmd.Wait()
		return "the recorder did not start"
	}
	time.Sleep(200 * time.Millisecond)
	start()
	for line.Scan() {
	}
	if err := cmd.Wait(); err != nil {
		return err.Error()
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.png"))
	sort.Strings(files)
	apart := map[string]int{}
	var moving, frames []string
	last := ""
	for _, f := range files {
		img, err := readPNG(f)
		if err != nil {
			return err.Error()
		}
		e := edges(img)
		frames = append(frames, filepath.Base(f)+" "+e)
		var a []string
		for _, part := range strings.Split(e, "apart ")[1:] {
			a = append(a, strings.SplitN(part, ";", 2)[0])
		}
		if len(a) > 0 {
			key := strings.Join(a, " and ")
			apart[key]++
			if e != last {
				moving = append(moving, key)
			}
		}
		last = e
	}
	return map[string]any{"frames": len(files), "apart, frames each": apart, "apart, frame by frame": strings.Join(moving, ", "), "dir": dir}
}

// edges finds, along the middle row of a picture of the window, where the
// PDF view ends (the right end of its magenta) and where the bar mygo paints
// on the next page starts. Laid out, they are 80 points apart, as far as the
// margins of two pages: whatever else they are apart by, one of them is late.
func edges(img stdimage.Image) string {
	k := scale(img)
	y := int(height / 2 * k)
	w := img.Bounds().Dx()
	bar := func(c rgb) bool { return c.B > 200 && c.R < 80 } // the accent
	magenta := func(c rgb) bool { return c.R > 200 && c.G < 60 && c.B > 200 }
	end := -1 // past the last magenta pixel of the PDF view's right edge
	for x := w - 1; x >= 0; x-- {
		if magenta(at(img, x, y)) {
			end = x + 1
			break
		}
	}
	start := -1 // the first pixel of the bar past it
	for x := max(end, 0); x < w; x++ {
		if bar(at(img, x, y)) {
			start = x
			break
		}
	}
	// Quick Look's view, given a green ground, starts right past the bar
	// on its page.
	green := func(c rgb) bool { return c.G > 200 && c.R < 60 && c.B < 60 }
	ql := "Quick Look: not in the picture"
	for x := 0; x < w; x++ {
		if green(at(img, x, y)) {
			b := x - 1
			for b >= 0 && !bar(at(img, b, y)) {
				b--
			}
			if b >= 0 {
				ql = fmt.Sprintf("Quick Look from %.1f, its bar ends %.1f, apart %.1f", float64(x)/k, float64(b+1)/k, float64(x-b-1)/k)
			}
			break
		}
	}
	if end < 0 || start < 0 || end >= w {
		return fmt.Sprintf("PDF: not both in the picture; %s", ql)
	}
	return fmt.Sprintf("PDF ends %.1f, bar starts %.1f, apart %.1f; %s", float64(end)/k, float64(start)/k, float64(start-end)/k, ql)
}
