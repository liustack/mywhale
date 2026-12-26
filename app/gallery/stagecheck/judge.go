//go:build darwin

package main

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/liustack/mywhale/theme"
)

// shot is a frame the recorder wrote: BGRA pixels, at a time in
// microseconds.
type shot struct {
	w, h, row int
	pix       []byte
	at        int64
}

func readShot(path string) (*shot, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) < 12 {
		return nil, fmt.Errorf("%s: too short", path)
	}
	f := &shot{w: int(binary.LittleEndian.Uint32(b)), h: int(binary.LittleEndian.Uint32(b[4:])), row: int(binary.LittleEndian.Uint32(b[8:])), pix: b[12:]}
	if len(f.pix) < f.row*f.h {
		return nil, fmt.Errorf("%s: cut short", path)
	}
	f.at, _ = strconv.ParseInt(strings.TrimSuffix(filepath.Base(path), ".raw"), 10, 64)
	return f, nil
}

type rgb [3]int

func (f *shot) at3(x, y int) rgb {
	o := y*f.row + x*4
	return rgb{int(f.pix[o+2]), int(f.pix[o+1]), int(f.pix[o])}
}

func apart(a, b rgb) int {
	d := 0
	for i := range a {
		d = max(d, a[i]-b[i], b[i]-a[i])
	}
	return d
}

func black(c rgb) bool { return c[0] < 20 && c[1] < 20 && c[2] < 20 }

// scale is how many pixels a point is, in the frames.
func (f *shot) scale() float64 { return float64(f.w) / width }

// room is the part of the window files show in: below the bar and above
// the strip, which the controls float in and come and go.
func (f *shot) room() (top, bottom int) {
	k := f.scale()
	return int(float64(theme.BarHeight) * k), int((height - float64(theme.StripCell*theme.StripGrow+2*theme.MD)) * k)
}

// ground is the stage's color in the frame: at the top, above the controls
// of the bar, where no file comes even as it slides.
func (f *shot) ground() rgb {
	return f.at3(f.w/2, int(float64(theme.XS)*f.scale()))
}

// stuff is the content of a frame: what is not the stage, in the room.
const stuff = 12

type box struct{ x0, y0, x1, y1 int } // x1, y1 past the end

func (b box) empty() bool { return b.x1 <= b.x0 || b.y1 <= b.y0 }

// bounds is the box of what is not the stage in the room of a frame.
func (f *shot) bounds() box {
	top, bottom := f.room()
	g := f.ground()
	b := box{f.w, f.h, 0, 0}
	for y := top; y < bottom; y++ {
		for x := 0; x < f.w; x++ {
			if apart(f.at3(x, y), g) > stuff {
				b.x0, b.y0, b.x1, b.y1 = min(b.x0, x), min(b.y0, y), max(b.x1, x+1), max(b.y1, y+1)
			}
		}
	}
	return b
}

// edges are where the middle row of a box goes from one color to another,
// sharply, and where its middle column does.
func (f *shot) edges(b box) (across, down []int) {
	y, x0 := (b.y0+b.y1)/2, (b.x0+b.x1)/2
	for x := b.x0 + 1; x < b.x1; x++ {
		if apart(f.at3(x, y), f.at3(x-1, y)) > sharp {
			across = append(across, x)
		}
	}
	for y := b.y0 + 1; y < b.y1; y++ {
		if apart(f.at3(x0, y), f.at3(x0, y-1)) > sharp {
			down = append(down, y)
		}
	}
	return across, down
}

const sharp = 48

// verdict is what the frames of one open, turn or close showed.
type verdict struct {
	Frames   int // how many came
	Failures []string
	Late     int // frames that showed the stage and not yet the file
}

// shots reads the frames of a folder in order.
func shots(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.raw"))
	sort.Slice(files, func(i, j int) bool {
		a, _ := strconv.ParseInt(strings.TrimSuffix(filepath.Base(files[i]), ".raw"), 10, 64)
		b, _ := strconv.ParseInt(strings.TrimSuffix(filepath.Base(files[j]), ".raw"), 10, 64)
		return a < b
	})
	return files, err
}

// judgeStill judges the frames of a file coming in or going away where it
// is: every frame's content within the box of the file as it shows at rest
// (the last frame coming in, the first going away), no black in it, and no
// outline the file at rest has not, half a point off or more: a file that
// came in a point off, or in two places, would. Frames that show the stage
// all there and nothing of the file yet are counted: the file came late.
func judgeStill(dir string, coming bool) (v verdict, err error) {
	files, err := shots(dir)
	if err != nil || len(files) == 0 {
		return v, fmt.Errorf("no frames in %s", dir)
	}
	ref := files[len(files)-1]
	if !coming {
		ref = files[0]
	}
	rest, err := readShot(ref)
	if err != nil {
		return v, err
	}
	want := rest.bounds()
	if want.empty() {
		return v, fmt.Errorf("%s: nothing shows at rest", dir)
	}
	g := rest.ground()
	across, down := map[int]bool{}, map[int]bool{}
	a, d := rest.edges(want)
	for _, x := range a {
		across[x] = true
	}
	for _, y := range d {
		down[y] = true
	}
	near := func(m map[int]bool, at int) bool { return m[at] || m[at-1] || m[at+1] }
	inBox := (want.x1 - want.x0) * (want.y1 - want.y0)
	for _, path := range files {
		f, err := readShot(path)
		if err != nil {
			return v, err
		}
		v.Frames++
		name := filepath.Base(path)
		b := f.bounds()
		if !b.empty() && (b.x0 < want.x0-1 || b.y0 < want.y0-1 || b.x1 > want.x1+1 || b.y1 > want.y1+1) {
			v.fail(f, path, "%s: content at %v, outside the box at rest %v", name, b, want)
		}
		dark := 0
		for y := want.y0; y < want.y1; y++ {
			for x := want.x0; x < want.x1; x++ {
				if black(f.at3(x, y)) && !black(rest.at3(x, y)) {
					dark++
				}
			}
		}
		if float64(dark) > 0.005*float64(inBox) {
			v.fail(f, path, "%s: %d black pixels in the box", name, dark)
		}
		a, d := f.edges(want)
		for _, x := range a {
			if !near(across, x) {
				v.fail(f, path, "%s: an outline across at %d the file at rest has not", name, x)
				break
			}
		}
		for _, y := range d {
			if !near(down, y) {
				v.fail(f, path, "%s: an outline down at %d the file at rest has not", name, y)
				break
			}
		}
		if apart(f.ground(), g) == 0 && b.empty() {
			v.Late++
		}
	}
	return v, nil
}

// judgeTurn judges the frames of a turn: each file slides whole, as wide as
// it is at rest, with no black that neither end has.
func judgeTurn(dir string) (v verdict, err error) {
	files, err := shots(dir)
	if err != nil || len(files) < 2 {
		return v, fmt.Errorf("too few frames in %s", dir)
	}
	a, err := readShot(files[0])
	if err != nil {
		return v, err
	}
	b, err := readShot(files[len(files)-1])
	if err != nil {
		return v, err
	}
	widths := map[int]bool{}
	for _, f := range []*shot{a, b} {
		for _, c := range f.clusters() {
			widths[c[1]-c[0]] = true
		}
	}
	widest := 0
	for w := range widths {
		widest = max(widest, w)
	}
	darkest := max(a.dark(), b.dark())
	top, bottom := a.room()
	allowed := 0.005 * float64(a.w*(bottom-top))
	for _, path := range files {
		f, err := readShot(path)
		if err != nil {
			return v, err
		}
		v.Frames++
		name := filepath.Base(path)
		if d := f.dark(); float64(d-darkest) > allowed {
			v.fail(f, path, "%s: %d black pixels, the ends have %d", name, d, darkest)
		}
		gap := f.gap()
		for _, c := range f.clusters() {
			if c[0] <= edge || c[1] >= f.w-edge {
				continue // cut by the window's edge
			}
			if (c[0] < gap || c[1] > f.w-gap) && c[1]-c[0] < widest {
				// A file without a sheet, cut by the edge, can show a
				// pale strip at the edge that reads as ground, so the
				// piece left over stops short of it.
				continue
			}
			if w := c[1] - c[0]; !widths[w] && !widths[w-1] && !widths[w+1] && !widths[w-2] && !widths[w+2] {
				v.fail(f, path, "%s: a file %d pixels wide sliding, at rest %v", name, w, keys(widths))
				break
			}
		}
	}
	return v, nil
}

// edge is how far in from the window's side a file is cut by it: the
// window's own rim takes a pixel or two.
const edge = 3

func keys(m map[int]bool) []int {
	var out []int
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

// clusters are the runs of content along the middle row of the room, apart
// by more stage than a file has inside it.
func (f *shot) clusters() [][2]int {
	top, bottom := f.room()
	y, g, gap := (top+bottom)/2, f.ground(), f.gap()
	var out [][2]int
	start, end := -1, -1
	for x := 0; x < f.w; x++ {
		if apart(f.at3(x, y), g) <= stuff {
			continue
		}
		if start >= 0 && x-end > gap {
			out = append(out, [2]int{start, end})
			start = -1
		}
		if start < 0 {
			start = x
		}
		end = x + 1
	}
	if start >= 0 {
		out = append(out, [2]int{start, end})
	}
	return out
}

// gap is the stretch of ground that parts one file from the next.
func (f *shot) gap() int { return int(float64(theme.StageMargin) * f.scale()) }

func (f *shot) dark() int {
	top, bottom := f.room()
	n := 0
	for y := top; y < bottom; y++ {
		for x := 0; x < f.w; x++ {
			if black(f.at3(x, y)) {
				n++
			}
		}
	}
	return n
}

func abs(x int) int { return max(x, -x) }

// fail notes what is wrong with a frame, and keeps a picture of the first
// one each way it fails beside the frames.
func (v *verdict) fail(f *shot, path, format string, args ...any) {
	v.Failures = append(v.Failures, fmt.Sprintf(format, args...))
	if len(v.Failures) > 1 {
		return
	}
	f.save(strings.TrimSuffix(path, ".raw") + ".png")
}

// keepLast keeps the last frame of a step as a picture, to look at.
func keepLast(dir, to string) {
	files, err := shots(dir)
	if err != nil || len(files) == 0 {
		return
	}
	f, err := readShot(files[len(files)-1])
	if err != nil {
		return
	}
	f.save(to)
}

// save writes the frame as a PNG.
func (f *shot) save(to string) {
	img := image.NewRGBA(image.Rect(0, 0, f.w, f.h))
	for y := range f.h {
		for x := range f.w {
			c := f.at3(x, y)
			o := img.PixOffset(x, y)
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = uint8(c[0]), uint8(c[1]), uint8(c[2]), 255
		}
	}
	out, err := os.Create(to)
	if err != nil {
		return
	}
	defer out.Close()
	png.Encode(out, img)
}
