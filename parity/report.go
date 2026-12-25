package main

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/liustack/mywhale/parity/measure"
	"github.com/liustack/mywhale/parity/scene"
)

// scale is how many pixels a point is on the screens the bench measures on.
const scale = 2

// limit is how far apart the two may be for a kind of component. What is
// zero is not judged. Lengths are in points, colors out of 255, times in
// milliseconds, and the rest are shares of one.
type limit struct {
	Size, Radius, Color float64
	Ink, Steep          float64
	Mean, Shift         float64
	Wait, Took, Over    float64
	Far, Back           float64
	Steps               float64
}

func readLimits(path string) (map[string]limit, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]limit{}
	return out, json.Unmarshal(data, &out)
}

type row struct {
	scene, look, id string
	numbers         string
	wrong           []string
}

type report struct {
	dir    string
	limits map[string]limit
	rows   []row
	facts  []fact
	sheets []string
}

// states are the pictures of a scene beyond the one at rest, each made by a
// line both programs obey, and which cells it changes.
var states = map[string][]struct{ line, cell string }{
	"controls": {
		{"hover tool-rest", "tool-rest"}, {"press tool-rest", "tool-rest"},
		{"press button-plain", "button-plain"}, {"press button-prominent", "button-prominent"},
		{"press toggle-off", "toggle-off"}, {"press checkbox-off", "checkbox-off"}, {"press popup-rest", "popup-rest"},
	},
	"inputs": {
		{"focus field-filled", "field-filled"}, {"select field-filled", "field-filled"}, {"mark field-filled", "field-filled"},
		{"focus area-filled", "area-filled"}, {"select area-filled", "area-filled"}, {"mark area-filled", "area-filled"},
	},
}

// moves are what the scene of moving things films, and the part of the
// window, in pixels, that shows it alone.
var moves = []struct {
	id, line string
	at       image.Rectangle
}{
	{"flip", "flip flip", part(16, 48, 80, 56)},
	{"flip-back", "flip flip", part(16, 48, 80, 56)},
	{"popover-open", "open popover", part(230, 100, 200, 90)},
	{"popover-close", "close popover", part(230, 100, 200, 90)},
	{"sheet-open", "open sheet", part(240, 110, 160, 240)},
	{"sheet-close", "close sheet", part(240, 110, 160, 240)},
	{"pull", "pull scroll", part(24, 120, 180, 260)},
	{"ring", "focus caret", part(16, 392, 14, 50)}, // the field's left end, clear of its text
	{"caret", "focus caret", part(30, 392, 210, 50)},
}

func part(x, y, w, h int) image.Rectangle {
	return image.Rect(x*scale, y*scale, (x+w)*scale, (y+h)*scale)
}

// measure compares a scene in one look.
func (b *bench) measure(r *report, sc scene.Scene, look string) error {
	switch sc.Name {
	case scene.Window.Name:
		return b.whole(r, look)
	case scene.Bars.Name:
		return b.bars(r, look)
	case scene.Stretch.Name:
		if look == "dark" {
			return nil // the film is dark where the window is not
		}
		return b.stretch(r)
	}
	var ref, own shots
	for _, side := range []struct {
		name string
		to   *shots
	}{{"ref", &ref}, {"gallery", &own}} {
		got, err := b.collect(side.name, sc, look)
		if err != nil {
			return err
		}
		*side.to = got
	}
	name := sc.Name + "-" + look
	if err := r.compare(sc, look, "", sc.Cells, ref.rest, own.rest, name); err != nil {
		return err
	}
	if ref.front != nil {
		if err := r.compare(sc, look, "front ", sc.Cells, ref.front, own.front, name+"-front"); err != nil {
			return err
		}
	}
	for _, state := range []string{"", "front "} {
		if a, z := ref.films[state+"spin"], own.films[state+"spin"]; a != nil && z != nil {
			r.spins(sc, look, state, a, z)
		}
	}
	for i, st := range states[sc.Name] {
		if i >= len(ref.states) || i >= len(own.states) {
			break
		}
		verb, _, _ := strings.Cut(st.line, " ")
		if err := r.compare(sc, look, verb+" ", []scene.Cell{cellOf(sc, st.cell)}, ref.states[i], own.states[i], name+"-"+strings.ReplaceAll(st.line, " ", "-")); err != nil {
			return err
		}
	}
	for _, m := range moves {
		if a, z := ref.films[m.id], own.films[m.id]; a != nil && z != nil {
			if m.id == "caret" {
				r.blink(sc, look, measure.Pulse(a, m.at), measure.Pulse(z, m.at))
				continue
			}
			if m.id == "pull" {
				r.pull(sc, look, measure.Track(a, m.at), measure.Track(z, m.at))
				continue
			}
			p, q := measure.Follow(a, m.at), measure.Follow(z, m.at)
			r.move(sc, look, m.id, p, q)
			sheet := name + "-" + m.id + ".png"
			r.sheets = append(r.sheets, sheet)
			if err := save(filepath.Join(r.dir, sheet), measure.Stack([]*measure.Shot{strip(a, p.Wait, m.at), strip(z, q.Wait, m.at)})); err != nil {
				return err
			}
		}
	}
	return nil
}

// strip lays the frames of a move beside each other, one each 33 ms from
// when it starts to show.
func strip(film []measure.Frame, from time.Duration, at image.Rectangle) *measure.Shot {
	var out []*measure.Shot
	for t := from - 17*time.Millisecond; t < from+400*time.Millisecond; t += 33 * time.Millisecond {
		last := film[0].Shot
		for _, f := range film {
			if f.At <= t {
				last = f.Shot
			}
		}
		out = append(out, last.Cut(at))
	}
	return measure.Row(out)
}

func cellOf(sc scene.Scene, id string) scene.Cell {
	for _, c := range sc.Cells {
		if c.ID == id {
			return c
		}
	}
	panic("scene " + sc.Name + " has no cell " + id)
}

// shots are all the pictures of one side of a scene.
type shots struct {
	rest, front *measure.Shot
	states      []*measure.Shot
	films       map[string][]measure.Frame
}

func (b *bench) collect(side string, sc scene.Scene, look string) (out shots, err error) {
	if sc.Quiet {
		return b.still(side, sc, look)
	}
	w, err := b.open(side, sc, look)
	if err != nil {
		return out, err
	}
	defer w.close()
	if err := w.turn(false); err != nil {
		return out, err
	}
	if out.rest, err = w.shoot(); err != nil {
		return out, err
	}
	if !b.keys || sc.Name == "text" || sc.Name == "icons" || sc.Name == "avatars" {
		return out, nil
	}
	front, err := b.alone()
	if err != nil {
		return out, err
	}
	defer exec.Command(b.tool("shoot"), "raise", front).Run()
	if err := w.turn(true); err != nil {
		return out, err
	}
	if out.front, err = w.shoot(); err != nil {
		return out, err
	}
	for _, st := range states[sc.Name] {
		verb, _, _ := strings.Cut(st.line, " ")
		if err := w.say(st.line); err != nil {
			return out, err
		}
		time.Sleep(400 * time.Millisecond)
		s, err := w.shoot()
		if err != nil {
			return out, err
		}
		out.states = append(out.states, s)
		if verb == "hover" || verb == "press" {
			if err := w.say("leave"); err != nil {
				return out, err
			}
			time.Sleep(400 * time.Millisecond)
		}
	}
	if sc.Name == "moving" {
		out.films = map[string][]measure.Frame{}
		for _, m := range moves {
			length := 1200 * time.Millisecond
			if m.id == "caret" {
				length = 3 * time.Second // a few blinks
			}
			frames, err := w.held(strings.HasPrefix(m.line, "focus"), length, m.line)
			if err != nil {
				return out, err
			}
			out.films[m.id] = frames
		}
	}
	return out, nil
}

// still photographs a quiet scene behind and as if in front, and films what
// turns in it.
func (b *bench) still(side string, sc scene.Scene, look string) (out shots, err error) {
	defer func() { b.front = false }()
	for _, b.front = range []bool{false, true} {
		w, err := b.open(side, sc, look)
		if err != nil {
			return out, err
		}
		defer w.close()
		time.Sleep(time.Second) // ours waits a second for the keyboard before it draws as behind
		s, err := w.shoot()
		if err != nil {
			return out, err
		}
		film, err := w.film(1700*time.Millisecond, func() error { return nil })
		if err != nil {
			return out, err
		}
		if b.front {
			out.front, out.films["front spin"] = s, film
		} else {
			out.rest, out.films = s, map[string][]measure.Frame{"spin": film}
		}
	}
	return out, nil
}

// spins compares how the spinners turn.
func (r *report) spins(sc scene.Scene, look, state string, a, b []measure.Frame) {
	l := r.limits["spin"]
	for _, c := range sc.Cells {
		if c.Kind != "spin" {
			continue
		}
		at := image.Rect(int(c.X)*scale, int(c.Y)*scale, int(c.X+c.W)*scale, int(c.Y+c.H)*scale)
		p, q := measure.Turning(a, at), measure.Turning(b, at)
		say := func(t measure.Turn) string {
			return fmt.Sprintf("%.0f ms a turn, spokes %.0f%% to %.0f%%", float64(t.Period.Microseconds())/1000, 100*t.Faint, 100*t.Deep)
		}
		wrong := math.Abs(float64((p.Period-q.Period).Microseconds())/1000) > l.Took || math.Abs(p.Deep-q.Deep) > l.Ink || math.Abs(p.Faint-q.Faint) > l.Ink
		r.facts = append(r.facts, fact{look: look, what: state + c.ID, system: say(p), ours: say(q), wrong: wrong})
	}
}

// compare measures cells of two pictures of a scene and files what differs.
func (r *report) compare(sc scene.Scene, look, state string, cells []scene.Cell, a, b *measure.Shot, sheet string) error {
	const room = 8 // around a cell, for shadows and rings
	var strips []*measure.Shot
	for _, c := range cells {
		at := image.Rect(int(c.X-room)*scale, int(c.Y-room)*scale, int(c.X+c.W+room)*scale, int(c.Y+c.H+room)*scale)
		if c.Kind == "symbol" || c.Kind == "avatar" || sc.Quiet {
			at = image.Rect(int(c.X)*scale, int(c.Y)*scale, int(c.X+c.W)*scale, int(c.Y+c.H)*scale)
		}
		p, q := a.Cut(at), b.Cut(at)
		strips = append(strips, measure.Sheet(p, q, 4))
		if c.Kind == "side" {
			// The sign before a row and the count at its end, each on the
			// row's own color.
			for _, part := range []struct {
				id       string
				from, to float32
			}{{"icon", 14, 42}, {"count", c.W - 52, c.W - 14}} {
				at := image.Rect(int(c.X+part.from)*scale, int(c.Y+5)*scale, int(c.X+part.to)*scale, int(c.Y+c.H-5)*scale)
				p, q := a.Cut(at), b.Cut(at)
				// Behind, and for what is chosen, ours differs on purpose: the
				// count stays orange, and has no ground of its own.
				if part.id == "count" && state == "" {
					continue
				}
				l, m := measure.Of(p, p.At(0, 0)), measure.Of(q, q.At(0, 0))
				if l.Box.Empty() || m.Box.Empty() {
					continue // a count mywhale does not show
				}
				r.judge(row{scene: sc.Name, look: look, id: state + c.ID + "-" + part.id}, r.limits["side-"+part.id], l, m, measure.Between(p, q, p.At(0, 0), 6))
			}
			continue
		}
		if c.Kind == "avatar" || c.Kind == "popover" || c.Kind == "sheet" || c.Kind == "scroll" || c.Kind == "spin" {
			continue // looked at, not measured against each other
		}
		back := a.At(a.W-20, a.H-20)
		r.judge(row{scene: sc.Name, look: look, id: state + c.ID}, r.limits[c.Kind],
			measure.Of(p, back), measure.Of(q, back), measure.Between(p, q, back, 6))
	}
	name := sheet + ".png"
	r.sheets = append(r.sheets, name)
	return save(filepath.Join(r.dir, name), measure.Stack(strips))
}

func (r *report) judge(row row, l limit, a, b measure.Look, g measure.Gap) {
	pt := func(px int) float64 { return float64(px) / scale }
	wrong := func(max, by float64, what string) {
		if max > 0 && by > max {
			row.wrong = append(row.wrong, what)
		}
	}
	dw, dh := pt(b.Box.Dx()-a.Box.Dx()), pt(b.Box.Dy()-a.Box.Dy())
	wrong(l.Size, max(math.Abs(dw), math.Abs(dh)), "size")
	wrong(l.Radius, math.Abs(b.Radius-a.Radius)/scale, "radius")
	color := 0.0
	for k := range 3 {
		color = max(color, math.Abs(a.Fill[k]-b.Fill[k]))
	}
	wrong(l.Color, color, "color")
	ink, steep := b.Ink/a.Ink-1, b.Steep/a.Steep-1
	wrong(l.Ink, math.Abs(ink), "ink")
	wrong(l.Steep, math.Abs(steep), "edges")
	wrong(l.Mean, g.Mean, "pixels")
	wrong(l.Shift, max(math.Abs(pt(g.Shift.X)), math.Abs(pt(g.Shift.Y))), "place")
	row.numbers = fmt.Sprintf("%.1f×%.1f → %.1f×%.1f | %.1f → %.1f | %s → %s | %+.1f%% | %+.1f%% | %.0f%% → %.0f%% | %.1f%% | %+.1f, %+.1f",
		pt(a.Box.Dx()), pt(a.Box.Dy()), pt(b.Box.Dx()), pt(b.Box.Dy()), a.Radius/scale, b.Radius/scale, hex(a.Fill), hex(b.Fill),
		100*ink, 100*steep, 100*a.Soft, 100*b.Soft, 100*g.Mean, pt(g.Shift.X), pt(g.Shift.Y))
	r.rows = append(r.rows, row)
}

func hex(c [3]float64) string { return fmt.Sprintf("#%02x%02x%02x", int(c[0]), int(c[1]), int(c[2])) }

func (r *report) move(sc scene.Scene, look, id string, p, q measure.Move) {
	l, line := r.limits["motion"], row{scene: sc.Name, look: look, id: "move " + id}
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
	if ms(q.Wait)-ms(p.Wait) > l.Wait {
		line.wrong = append(line.wrong, "wait")
	}
	if math.Abs(ms(q.Took)-ms(p.Took)) > l.Took {
		line.wrong = append(line.wrong, "time")
	}
	if math.Abs(q.Over-p.Over) > l.Over {
		line.wrong = append(line.wrong, "overshoot")
	}
	path := func(m measure.Move) string {
		var out []string
		for _, s := range m.Path {
			if at := s.At - m.Wait; at >= -20*time.Millisecond && at <= m.Took+20*time.Millisecond {
				out = append(out, fmt.Sprintf("%.0f:%.2f", ms(at), s.To))
			}
		}
		return strings.Join(out, " ")
	}
	line.numbers = fmt.Sprintf("wait %.0f → %.0f ms | took %.0f → %.0f ms | over %.0f%% → %.0f%% | %s | %s", ms(p.Wait), ms(q.Wait), ms(p.Took), ms(q.Took), 100*p.Over, 100*q.Over, path(p), path(q))
	r.rows = append(r.rows, line)
}

func (r *report) blink(sc scene.Scene, look string, a, b measure.Beat) {
	line := row{scene: sc.Name, look: look, id: "move caret"}
	l := r.limits["motion"]
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
	if math.Abs(ms(a.Shown-b.Shown)) > l.Took || math.Abs(ms(a.Hidden-b.Hidden)) > l.Took {
		line.wrong = append(line.wrong, "time")
	}
	if math.Abs(ms(a.Fade-b.Fade)) > l.Took {
		line.wrong = append(line.wrong, "fade")
	}
	line.numbers = fmt.Sprintf("shown %.0f → %.0f ms | hidden %.0f → %.0f ms | fades %.0f → %.0f ms | |",
		ms(a.Shown), ms(b.Shown), ms(a.Hidden), ms(b.Hidden), ms(a.Fade), ms(b.Fade))
	r.rows = append(r.rows, line)
}

func (r *report) pull(sc scene.Scene, look string, a, b measure.Pulled) {
	line, l := row{scene: sc.Name, look: look, id: "move pull"}, r.limits["motion"]
	if math.Abs(a.Far-b.Far)/scale > l.Far {
		line.wrong = append(line.wrong, "distance")
	}
	if float64((a.Back - b.Back).Abs().Milliseconds()) > l.Back {
		line.wrong = append(line.wrong, "time")
	}
	path := func(m measure.Pulled) string {
		var out []string
		for _, s := range m.Path {
			if s.At >= 0 {
				out = append(out, fmt.Sprintf("%d:%.1f", s.At.Milliseconds(), s.To/scale))
			}
		}
		return strings.Join(out, " ")
	}
	line.numbers = fmt.Sprintf("goes %.1f → %.1f pt past | back in %d → %d ms | | %s | %s", a.Far/scale, b.Far/scale, a.Back.Milliseconds(), b.Back.Milliseconds(), path(a), path(b))
	r.rows = append(r.rows, line)
}

// felt writes the facts, what is beyond the limits first.
func (r *report) felt(out *strings.Builder) {
	if len(r.facts) == 0 {
		return
	}
	out.WriteString("\n## Use\n\n| what | beyond | system | ours |\n| --- | --- | --- | --- |\n")
	for _, wrong := range []bool{true, false} {
		for _, f := range r.facts {
			if f.wrong != wrong {
				continue
			}
			mark := ""
			if wrong {
				mark = "yes"
			}
			clean := strings.NewReplacer("|", "‸", "\n", "⏎").Replace
			fmt.Fprintf(out, "| %s | %s | %s | %s |\n", clean(strings.TrimSpace(f.look+" "+f.what)), mark, clean(f.system), clean(f.ours))
		}
	}
}

// write files the report, what is beyond the limits first.
func (r *report) write() (string, error) {
	var out strings.Builder
	out.WriteString("# Parity report\n\nEvery pair reads system → ours. Pictures show the system, ours, and twice the difference, at 4×.\n")
	table := func(title string, pick func(row) bool, head string) {
		n := 0
		for _, w := range r.rows {
			if !pick(w) {
				continue
			}
			if n == 0 {
				fmt.Fprintf(&out, "\n## %s\n\n%s\n", title, head)
			}
			n++
			fmt.Fprintf(&out, "| %s %s | %s | %s |\n", w.look, w.id, strings.Join(w.wrong, ", "), w.numbers)
		}
	}
	const still = "| what | beyond | size, pt | radius | fill | ink | edges | soft pixels | pixels off | moved, pt |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |"
	const film = "| what | beyond | wait | took | over | system's path, ms:share | ours |\n| --- | --- | --- | --- | --- | --- | --- |"
	moving := func(w row) bool { return strings.HasPrefix(w.id, "move ") }
	table("Beyond the limits", func(w row) bool { return len(w.wrong) > 0 && !moving(w) }, still)
	table("Motion", moving, film)
	table("Within the limits", func(w row) bool { return len(w.wrong) == 0 && !moving(w) }, still)
	r.felt(&out)
	out.WriteString("\n## Pictures\n\n")
	for _, name := range r.sheets {
		fmt.Fprintf(&out, "- [%s](%s)\n", strings.TrimSuffix(name, ".png"), name)
	}
	path := filepath.Join(r.dir, "report.md")
	return path, os.WriteFile(path, []byte(out.String()), 0o644)
}
