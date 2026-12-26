//go:build darwin

package main

import (
	"bufio"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/ebitengine/purego/objc"
)

// films are how many times each file is opened, turned and closed on film.
const films = 20

// filmPictures films the gallery opening, turning and closing pictures again
// and again, and judges every frame (judge.go). Only the frames of what
// failed stay, as pictures.
func (ck *check) filmPictures(recorder string) {
	dir, err := os.MkdirTemp("", "stagecheck-pictures")
	if err != nil {
		ck.report["error"] = err.Error()
		return
	}
	defer os.RemoveAll(dir)
	paths, err := pictures(dir)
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
	ck.report["film of pictures"] = sum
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
