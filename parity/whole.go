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
	return shoot("own-front")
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
