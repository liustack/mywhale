package main

import (
	"fmt"
	"image"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/liustack/mywhale/parity/measure"
	"github.com/liustack/mywhale/parity/scene"
)

// parts are the parts of a window to look at up close, in points.
var parts = []struct {
	id string
	at image.Rectangle
}{
	{"lights", image.Rect(0, 0, 150, 56)},
	{"toolbar", image.Rect(1240-150, 0, 1240, 56)},
	{"seam", image.Rect(264-20, 300, 264+20, 340)},
	{"sidebar", image.Rect(0, 40, 268, 200)},
}

// whole photographs mywhale's own window and the system's, at rest and with
// the keyboard, whole and part by part. What they hold differs, so it is
// looked at and not judged.
func (b *bench) whole(r *report, look string) error {
	ref, err := b.open("ref", scene.Window, look)
	if err != nil {
		return err
	}
	defer ref.close()
	app := exec.Command(b.tool("mywhale"), "-fake", "-theme", look)
	if err := app.Start(); err != nil {
		return err
	}
	defer func() {
		app.Process.Kill()
		app.Wait()
	}()
	time.Sleep(3 * time.Second)
	id, err := exec.Command(b.tool("shoot"), "window", fmt.Sprint(app.Process.Pid)).Output()
	if err != nil {
		return err
	}
	own := &window{b: b, cmd: app, id: strings.TrimSpace(string(id)), name: "mywhale"}

	casts := map[string][2]measure.Shade{}
	shoot := func(state string) error {
		time.Sleep(700 * time.Millisecond) // what fades as the keyboard comes and goes
		p, err := ref.shoot()
		if err != nil {
			return err
		}
		q, err := own.shoot()
		if err != nil {
			return err
		}
		a, err := ref.cast()
		if err != nil {
			return err
		}
		z, err := own.cast()
		if err != nil {
			return err
		}
		casts[state] = [2]measure.Shade{measure.ReadShade(a), measure.ReadShade(z)}
		return r.window(look, state, p, q)
	}
	// Opened last, mywhale has the keyboard: the reference takes it, and then
	// the other way around. What each looks like with it is of one picture.
	front, err := b.alone()
	if err != nil {
		return err
	}
	defer exec.Command(b.tool("shoot"), "raise", front).Run()
	turn := func(w *window) error {
		return command(b.tool("shoot"), "raise", fmt.Sprint(w.cmd.Process.Pid))
	}
	if err := turn(ref); err != nil {
		return err
	}
	if err := shoot("ref-front"); err != nil {
		return err
	}
	if err := turn(own); err != nil {
		return err
	}
	if err := shoot("own-front"); err != nil {
		return err
	}
	r.shade(look, "window in front", casts["ref-front"][0], casts["own-front"][1])
	r.shade(look, "window behind", casts["own-front"][0], casts["ref-front"][1])
	return nil
}

func (r *report) shade(look, what string, p, q measure.Shade) {
	l := r.limits["shade"]
	pt := func(px int) float64 { return float64(px) / scale }
	r.num(look, what+", shadow to the left", "pt", pt(p.Left), pt(q.Left), l.Size)
	r.num(look, what+", shadow above", "pt", pt(p.Top), pt(q.Top), l.Size)
	r.num(look, what+", shadow below", "pt", pt(p.Bottom), pt(q.Bottom), l.Size)
	r.num(look, what+", shadow at its foot", "%", 100*p.Near, 100*q.Near, 100*l.Ink)
	r.num(look, what+", shadow 20 pt below", "%", 100*p.Away, 100*q.Away, 100*l.Ink)
	r.num(look, what+", corner", "pt", pt(p.Corner), pt(q.Corner), l.Radius)
}

func (r *report) window(look, state string, a, b *measure.Shot) error {
	name := "window-" + look + "-" + state
	sheets := map[string]*measure.Shot{name: measure.Row([]*measure.Shot{a, b})}
	for _, p := range parts {
		at := image.Rectangle{Min: p.at.Min.Mul(scale), Max: p.at.Max.Mul(scale)}
		sheets[name+"-"+p.id] = measure.Sheet(a.Cut(at), b.Cut(at), 4)
	}
	for _, id := range append([]string{""}, "-lights", "-toolbar", "-seam", "-sidebar") {
		r.sheets = append(r.sheets, name+id+".png")
		if err := save(filepath.Join(r.dir, name+id+".png"), sheets[name+id]); err != nil {
			return err
		}
	}
	return nil
}
