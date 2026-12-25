package main

import (
	"fmt"
	"image"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/liustack/mywhale/parity/editing"
	"github.com/liustack/mywhale/parity/measure"
	"github.com/liustack/mywhale/parity/scene"
)

// fact is something measured on both sides that no pair of pictures shows:
// how far a press goes, how long something stays, what a key does.
type fact struct {
	look, what   string
	system, ours string
	wrong        bool
}

// num files a number, wrong if the two are more than limit apart.
func (r *report) num(look, what, unit string, system, ours, limit float64) {
	r.facts = append(r.facts, fact{look, what, fmt.Sprintf("%.1f %s", system, unit), fmt.Sprintf("%.1f %s", ours, unit),
		limit > 0 && math.Abs(system-ours) > limit})
}

func (r *report) ink(look, what string, system, ours [3]float64, limit float64) {
	r.facts = append(r.facts, fact{look, what, hex(system), hex(ours), limit > 0 && far(system, ours) > limit})
}

// barred is what one side's scroll bar did under one setting.
type barred struct {
	rest, over  measure.Bar
	stay, fade  time.Duration
	paged, held float64 // points the list went by a press on the track, and by a drag of 60
	pictures    []*measure.Shot
}

// bars has both scroll a list and use its bar, with the system's "Show
// scroll bars" at each of its settings.
func (b *bench) bars(r *report, look string) error {
	c := scene.Bars.Cells[0]
	strip := part(int(c.X+c.W)-20, int(c.Y), 20, int(c.H))
	l := r.limits["bar"]
	for _, setting := range []string{"WhenScrolling", "Always"} {
		var got [2]barred
		for i, side := range []string{"ref", "gallery"} {
			var err error
			if got[i], err = b.bar(side, look, setting, strip); err != nil {
				return err
			}
		}
		p, q := got[0], got[1]
		what := map[string]string{"WhenScrolling": "scroll bar, ", "Always": "scroll bar always shown, "}[setting]
		length := func(px int) float64 { return float64(px) / scale }
		r.num(look, what+"width", "pt", length(p.rest.Thumb.Dx()), length(q.rest.Thumb.Dx()), l.Size)
		r.num(look, what+"from the edge", "pt", length(strip.Dx()-p.rest.Thumb.Max.X), length(strip.Dx()-q.rest.Thumb.Max.X), l.Size)
		r.num(look, what+"length", "pt", length(p.rest.Thumb.Dy()), length(q.rest.Thumb.Dy()), 2*l.Size)
		r.ink(look, what+"thumb", p.rest.Fill, q.rest.Fill, l.Color)
		if setting == "Always" {
			r.ink(look, what+"track", p.rest.Track, q.rest.Track, l.Color)
		} else {
			ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
			r.num(look, what+"stays", "ms", ms(p.stay), ms(q.stay), l.Wait)
			r.num(look, what+"fades", "ms", ms(p.fade), ms(q.fade), l.Took)
			r.num(look, what+"width under the mouse", "pt", length(p.over.Thumb.Dx()), length(q.over.Thumb.Dx()), l.Size)
		}
		r.num(look, what+"a press on the track goes", "pt", p.paged, q.paged, l.Far)
		r.num(look, what+"a drag of 60 goes", "pt", p.held, q.held, l.Far)
		name := "bars-" + look + "-" + strings.ToLower(setting) + ".png"
		r.sheets = append(r.sheets, name)
		var sheets []*measure.Shot
		for i := range p.pictures {
			sheets = append(sheets, measure.Sheet(p.pictures[i], q.pictures[i], 4))
		}
		if err := save(filepath.Join(r.dir, name), measure.Row(sheets)); err != nil {
			return err
		}
	}
	return nil
}

func (b *bench) bar(side, look, setting string, strip image.Rectangle) (out barred, err error) {
	w, err := b.open(side, scene.Bars, look, "-AppleShowScrollBars", setting)
	if err != nil {
		return out, err
	}
	defer w.close()
	do := func(wait time.Duration, line string, args ...any) {
		if err == nil {
			err = w.say(fmt.Sprintf(line, args...))
			time.Sleep(wait)
		}
	}
	at := func() float64 {
		said, e := w.hear("where list")
		if e != nil && err == nil {
			err = e
		}
		v, _ := strconv.ParseFloat(said, 64)
		return v
	}
	// shot is the bar after a line, once it settled. A photograph takes longer
	// than an overlay bar stays, on a busy Mac: that one is filmed.
	shot := func(lines ...string) *measure.Shot {
		s := shotNone
		if err != nil {
			return s
		}
		if setting == "Always" {
			for _, line := range lines {
				do(300*time.Millisecond, "%s", line)
			}
			if err == nil {
				s, err = w.shoot()
			}
		} else {
			var film []measure.Frame
			until := time.Duration(len(lines)) * 230 * time.Millisecond
			film, err = w.film(until+300*time.Millisecond, func() error {
				for _, line := range lines {
					do(230*time.Millisecond, "%s", line)
				}
				return err
			})
			for _, f := range film {
				if f.At < until+150*time.Millisecond {
					s = f.Shot
				}
			}
		}
		if err != nil {
			return shotNone
		}
		s = s.Cut(strip)
		out.pictures = append(out.pictures, s)
		return s
	}
	if setting == "WhenScrolling" {
		film, err := w.film(2*time.Second, func() error { return w.say("scroll list 200") })
		if err != nil {
			return out, err
		}
		out.stay, out.fade = measure.Stay(film, strip)
	}
	out.rest = measure.ReadBar(shot("scroll list 300"))
	thumb := (out.rest.Thumb.Min.Y + out.rest.Thumb.Max.Y) / 2 / scale
	// It shows again as it scrolls, away and back.
	out.over = measure.ReadBar(shot("scroll list 310", "scroll list 300", fmt.Sprintf("over list %d", thumb)))
	do(230*time.Millisecond, "scroll list 310")
	do(230*time.Millisecond, "scroll list 300")
	from := at()
	do(100*time.Millisecond, "grab list %d", thumb)
	do(100*time.Millisecond, "drag list %d", thumb+60)
	out.held = at() - from
	do(100*time.Millisecond, "drop")
	do(220*time.Millisecond, "scroll list 100")
	from = at()
	do(50*time.Millisecond, "over list 285")
	do(700*time.Millisecond, "grab list 285")
	out.paged = at() - from
	do(0, "drop")
	return out, err
}

var shotNone = &measure.Shot{W: 1, H: 1, Pix: make([][3]float64, 1)}

// tips has both show the tooltip of a button. The system's is a window of its
// own, shown by AppKit's own manager; ours is in our window.
func (b *bench) tips(r *report, look string) error {
	sc, err := scene.Named("controls")
	if err != nil {
		return err
	}
	ref, err := b.open("ref", sc, look)
	if err != nil {
		return err
	}
	defer ref.close()
	var wait, id, right, below, wide, high float64
	var said string
	for range 3 { // the user's own mouse, moved or pressed meanwhile, takes it away
		if said, err = ref.hear("tip tool-rest"); err != nil {
			return err
		}
		if said != "no tooltip" {
			break
		}
	}
	if _, err := fmt.Sscan(said, &wait, &id, &right, &below, &wide, &high); err != nil {
		return fmt.Errorf("the system's tooltip: %q", said)
	}
	time.Sleep(100 * time.Millisecond)
	tip := *ref
	tip.id = strconv.Itoa(int(id))
	p, err := tip.shoot()
	if err != nil {
		return err
	}
	if err := ref.say("untip"); err != nil {
		return err
	}
	own, err := b.open("gallery", sc, look)
	if err != nil {
		return err
	}
	defer own.close()
	c := cellOf(sc, "tool-rest")
	from := image.Pt(int(c.X+16), int(c.Y+c.H/2))
	around := part(int(c.X)-60, int(c.Y)-34, 240, 108)
	film, err := own.film(2500*time.Millisecond, func() error { return own.say("hover tool-rest") })
	if err != nil {
		return err
	}
	// The button's own light comes first, and does not count.
	button := part(int(c.X), int(c.Y+c.H/2)-14, int(c.W), 28).Intersect(around).Sub(around.Min)
	var first, last *measure.Shot
	var came time.Duration
	for _, f := range film {
		s := f.Shot.Cut(around)
		if first == nil {
			first = s
		}
		if last = s; came == 0 && f.At > 0 && !tipIn(first, s, button).Empty() {
			came = f.At
		}
	}
	l := r.limits["tip"]
	r.num(look, "tooltip, waits", "ms", wait, float64(came.Milliseconds()), l.Wait)
	box := tipIn(first, last, button)
	if box.Empty() {
		return fmt.Errorf("our tooltip never showed")
	}
	q := last.Cut(box)
	r.num(look, "tooltip, height", "pt", high, float64(box.Dy())/scale, l.Size)
	r.num(look, "tooltip, right of the mouse", "pt", right, float64(box.Min.X+around.Min.X)/scale-float64(from.X), l.Shift)
	r.num(look, "tooltip, below the mouse", "pt", below, float64(box.Min.Y+around.Min.Y)/scale-float64(from.Y), l.Shift)
	r.ink(look, "tooltip, ground", p.At(p.W/2, 5), q.At(q.W/2, 5), l.Color)
	name := "tip-" + look + ".png"
	r.sheets = append(r.sheets, name)
	return save(filepath.Join(r.dir, name), measure.Stack([]*measure.Shot{p, q}))
}

// tipIn finds the tooltip that s shows and before did not, clear of the
// button: what of the change has the color most of it has.
func tipIn(before, s *measure.Shot, button image.Rectangle) image.Rectangle {
	count := map[[3]float64]int{}
	var ground [3]float64
	each := func(do func(x, y int, p [3]float64)) {
		for y := range s.H {
			for x := range s.W {
				if !image.Pt(x, y).In(button) && far(before.At(x, y), s.At(x, y)) > 8 {
					do(x, y, s.At(x, y))
				}
			}
		}
	}
	each(func(_, _ int, p [3]float64) {
		if count[p]++; count[p] > count[ground] {
			ground = p
		}
	})
	if count[ground] < 200 {
		return image.Rectangle{}
	}
	rows, cols := make([]int, s.H), make([]int, s.W)
	each(func(x, y int, p [3]float64) {
		if far(p, ground) < 3 {
			rows[y]++
			cols[x]++
		}
	})
	left, right := long(cols)
	top, bottom := long(rows)
	return image.Rect(left, top, right, bottom)
}

// long is the part of counts from the first to the last that is at least
// three fifths of the largest: a shadow has the color of what casts it in places.
func long(counts []int) (from, to int) {
	least := slices.Max(counts) * 3 / 5
	from = slices.IndexFunc(counts, func(n int) bool { return n >= least })
	for i, n := range counts {
		if n >= least {
			to = i + 1
		}
	}
	return from, to
}

// far is how far apart two colors are, in the channel where most.
func far(a, b [3]float64) float64 {
	out := 0.0
	for k := range 3 {
		out = max(out, math.Abs(a[k]-b[k]))
	}
	return out
}

// stretch has both change the size of their windows, by the program and by
// the mouse at the corner, and looks in each frame whether what keeps to the
// right and the bottom is where it belongs.
func (b *bench) stretch(r *report) error {
	for _, way := range []struct{ line, what string }{{"stretch", "resizing"}, {"edge", "dragging the corner"}} {
		var off, frames [2]float64
		for i, side := range []string{"ref", "gallery"} {
			w, err := b.open(side, scene.Stretch, "light")
			if err != nil {
				return err
			}
			film, err := w.film(1500*time.Millisecond, func() error { return w.say(way.line) })
			w.close()
			if err != nil {
				return err
			}
			for _, f := range film {
				right, bottom, ok := measure.Corner(f.Shot)
				if !ok {
					continue
				}
				frames[i]++
				off[i] = max(off[i], math.Abs(float64(right)/scale-24), math.Abs(float64(bottom)/scale-24))
			}
			if frames[i] == 0 {
				return fmt.Errorf("%s: the corner is not in the window", side)
			}
		}
		l := r.limits["stretch"]
		r.num("light", way.what+", the corner is off by at most", "pt", off[0], off[1], l.Shift)
		r.num("light", way.what+", frames filmed", "", frames[0], frames[1], l.Steps)
	}
	return nil
}

// typing takes every step of package editing on both sides.
func (b *bench) typing(r *report) error {
	if err := command("swiftc", "-swift-version", "5", "-O", "-o", b.tool("editing"), filepath.Join("parity", "editing", "main.swift")); err != nil {
		return err
	}
	rows, err := editing.Run(b.tool("editing"))
	if err != nil {
		return err
	}
	apart := 0
	for _, row := range rows {
		for _, i := range row.Differs() {
			apart++
			r.facts = append(r.facts, fact{"", row.What + ": " + strings.Join(row.Steps[:i+1], ", "), row.System[i], row.Ours[i], false})
		}
	}
	steps := 0
	for _, row := range rows {
		steps += len(row.Steps)
	}
	r.num("", fmt.Sprintf("editing, steps of %d that end otherwise", steps), "", 0, float64(apart), r.limits["editing"].Steps)
	return nil
}
