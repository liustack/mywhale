package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/liustack/mywhale/parity/measure"
	"github.com/liustack/mywhale/parity/scene"
)

// window is one of the two programs, running, with its window open.
type window struct {
	b    *bench
	cmd  *exec.Cmd
	in   io.WriteCloser
	out  *bufio.Scanner
	id   string
	name string
}

// open starts the reference or the gallery on a scene, with settings of the
// user's ("-AppleShowScrollBars", "Always") as they would be for it alone.
func (b *bench) open(name string, sc scene.Scene, look string, defaults ...string) (*window, error) {
	x, y, _ := strings.Cut(b.at, ",")
	args := []string{"-scene", sc.Name, "-theme", look, "-x", x, "-y", y}
	if b.quiet(sc) {
		args = append(args, "-quiet")
		if b.front {
			args = append(args, "-front")
		}
	}
	quiet := args[8:]
	if name == "gallery" && b.proposed {
		args = append(args, "-proposed")
	}
	if name == "gallery" && b.system {
		args = append(args, "-system")
	}
	if name == "ref" {
		data, err := json.Marshal(sc)
		if err != nil {
			return nil, err
		}
		path := b.tool(sc.Name + ".json")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return nil, err
		}
		args = append([]string{"-scene", path, "-theme", look, "-at", b.at}, quiet...)
	}
	args = append(append(args, "--"), defaults...)
	w := &window{b: b, cmd: exec.Command(b.tool(name), args...), name: name}
	w.cmd.Stderr = os.Stderr
	var err error
	if w.in, err = w.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := w.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := w.cmd.Start(); err != nil {
		return nil, err
	}
	w.out = bufio.NewScanner(out)
	if !w.out.Scan() {
		w.close()
		return nil, fmt.Errorf("%s opened no window", name)
	}
	w.id = strings.TrimPrefix(w.out.Text(), "window ")
	time.Sleep(time.Second) // the first frame, and what fades in
	return w, nil
}

// quiet reports whether a scene is measured with programs that cannot take the
// keyboard at all, and only draw as if they had it: whoever uses the Mac types
// on undisturbed.
func (b *bench) quiet(sc scene.Scene) bool { return sc.Quiet || !b.keys }

// close ends the program, and with it its window.
func (w *window) close() {
	w.in.Close()
	w.cmd.Wait()
}

// say has the program obey a line, and waits until it has.
func (w *window) say(line string) error {
	_, err := w.ask(line)
	return err
}

// ask is say, and reports whether the window has the keyboard.
func (w *window) ask(line string) (key bool, err error) {
	said, err := w.hear(line)
	return said == "key", err
}

// hear is say, and returns what the program answered.
func (w *window) hear(line string) (string, error) {
	if _, err := fmt.Fprintln(w.in, line); err != nil {
		return "", err
	}
	if !w.out.Scan() {
		return "", fmt.Errorf("%s ended at %q", w.name, line)
	}
	return w.out.Text(), nil
}

// turn has the window take the keyboard, or give it up, and waits until it
// did: what has it looks different, so a picture of the wrong state would
// count as a difference of the components.
func (w *window) turn(key bool) error {
	line := "rest"
	if key {
		line = "activate"
	}
	for range 10 {
		if key {
			if err := command(w.b.tool("shoot"), "raise", fmt.Sprint(w.cmd.Process.Pid)); err != nil {
				return err
			}
		}
		if _, err := w.ask(line); err != nil {
			return err
		}
		time.Sleep(300 * time.Millisecond)
		if got, err := w.ask("look"); err != nil {
			return err
		} else if got == key {
			time.Sleep(400 * time.Millisecond) // what fades between the two
			return nil
		}
	}
	return fmt.Errorf("%s: the window does not obey %q", w.name, line)
}

// held films with the keyboard in the window, if the film needs it: another
// program may take it meanwhile, and what needs it then shows nothing. So it
// films again until the window had it before and after.
func (w *window) held(needs bool, length time.Duration, line string) ([]measure.Frame, error) {
	for range 3 {
		if needs {
			if key, err := w.ask("look"); err != nil {
				return nil, err
			} else if !key {
				if err := w.turn(true); err != nil {
					return nil, err
				}
			}
		}
		kept := true
		frames, err := w.film(length, func() error {
			at := time.Now()
			if err := w.say(line); err != nil || !needs {
				return err
			}
			time.Sleep(length - 300*time.Millisecond - time.Since(at))
			var err error
			kept, err = w.ask("look")
			return err
		})
		if err != nil || kept {
			return frames, err
		}
	}
	return nil, fmt.Errorf("%s: another program keeps taking the keyboard", w.name)
}

const srgb = "/System/Library/ColorSync/Profiles/sRGB Profile.icc"

// shoot photographs the window alone, in sRGB.
func (w *window) shoot() (*measure.Shot, error) {
	path := w.b.tool("shot.png")
	if err := command("screencapture", "-x", "-o", "-l", w.id, path); err != nil {
		return nil, err
	}
	defer os.Remove(path)
	if err := command("sips", "--matchTo", srgb, path, "--out", path); err != nil {
		return nil, err
	}
	return measure.Load(path)
}

// cast photographs the window with its shadow, clear where neither is.
func (w *window) cast() (image.Image, error) {
	path := w.b.tool("cast.png")
	if err := command("screencapture", "-x", "-l", w.id, path); err != nil {
		return nil, err
	}
	defer os.Remove(path)
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

// film records the window while act runs, and returns its frames, timed from
// the start of act.
func (w *window) film(length time.Duration, act func() error) ([]measure.Frame, error) {
	dir, err := os.MkdirTemp(w.b.tmp, "film-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	cam := exec.Command(w.b.tool("shoot"), "film", w.id, fmt.Sprint(length.Seconds()), dir)
	cam.Stderr = os.Stderr
	out, err := cam.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cam.Start(); err != nil {
		return nil, err
	}
	rolling := bufio.NewScanner(out)
	if !rolling.Scan() {
		return nil, fmt.Errorf("the camera did not start: %w", cam.Wait())
	}
	from := time.Now()
	clock, err := strconv.ParseFloat(strings.TrimPrefix(rolling.Text(), "rolling "), 64)
	if err != nil {
		return nil, err
	}
	time.Sleep(200 * time.Millisecond) // a few frames of how it was
	start := time.Since(from)
	if err := act(); err != nil {
		return nil, err
	}
	if err := cam.Wait(); err != nil {
		return nil, err
	}
	names, err := filepath.Glob(filepath.Join(dir, "*.png"))
	if err != nil {
		return nil, err
	}
	var frames []measure.Frame
	for _, name := range names {
		us, err := strconv.ParseInt(strings.TrimSuffix(filepath.Base(name), ".png"), 10, 64)
		if err != nil {
			return nil, err
		}
		s, err := measure.Load(name)
		if err != nil {
			return nil, err
		}
		at := time.Duration(us)*time.Microsecond - time.Duration(clock*float64(time.Second)) - start
		frames = append(frames, measure.Frame{At: at, Shot: s})
	}
	slices.SortFunc(frames, func(a, b measure.Frame) int { return int(a.At - b.At) })
	return frames, nil
}

// alone waits until nobody has touched the Mac for a while, so that a window
// that takes the keyboard takes no one's typing, and returns what to put back
// in front afterwards.
func (b *bench) alone() (front string, err error) {
	for range 120 {
		out, err := exec.Command(b.tool("shoot"), "idle").Output()
		if err != nil {
			return "", err
		}
		if s, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64); err != nil {
			return "", err
		} else if s > 5 {
			out, err := exec.Command(b.tool("shoot"), "front").Output()
			return strings.TrimSpace(string(out)), err
		}
		time.Sleep(5 * time.Second)
	}
	return "", fmt.Errorf("the Mac was in use for ten minutes: run again later, or with -keys=false")
}

func save(path string, s *measure.Shot) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, s.Image())
}
