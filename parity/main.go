// Command parity holds mywhale's components against the system's own. It
// opens the same scenes twice, once drawn with AppKit (parity/ref) and once
// with mywhale's components (parity/gallery), photographs both windows on the
// same screen, and writes what differs as numbers and pictures.
//
//	go run ./parity -app ../mywhale-app -out /tmp/parity
//
// It needs macOS, Xcode's command line tools, and the permissions to record
// the screen and to control the Mac, for the program that runs it.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/liustack/mywhale/parity/scene"
)

type options struct {
	app      string
	out      string
	at       string
	scenes   string
	looks    string
	keys     bool
	proposed bool
	system   bool
}

func main() {
	var o options
	flag.StringVar(&o.app, "app", ".", "the checkout whose theme and components to measure; its files are only read")
	flag.StringVar(&o.out, "out", "", "where the report goes (a new temporary folder by default)")
	flag.StringVar(&o.at, "at", "100,100", "where the windows open, from the top left of the main screen: pick a screen whose scale is whole")
	flag.StringVar(&o.scenes, "scenes", "", "only these scenes, with commas between")
	flag.StringVar(&o.looks, "themes", "light,dark", "light, dark or both")
	flag.BoolVar(&o.keys, "keys", true, "also measure what needs the keyboard: focus, carets, motion. The windows come in front for it, once the Mac is left alone")
	flag.BoolVar(&o.proposed, "proposed", false, "draw ours with what would bring it to the system's: symbols at AppKit's size, its caret, its focus ring")
	flag.BoolVar(&o.system, "system", false, "embed the system's text view for several lines of text, to see what that brings")
	flag.Parse()
	if err := run(o); err != nil {
		log.Fatal(err)
	}
}

func run(o options) error {
	if o.out == "" {
		dir, err := os.MkdirTemp("", "parity-")
		if err != nil {
			return err
		}
		o.out = dir
	}
	if err := os.MkdirAll(o.out, 0o755); err != nil {
		return err
	}
	b := &bench{options: o}
	var err error
	if b.tmp, err = os.MkdirTemp("", "parity-build-"); err != nil {
		return err
	}
	defer os.RemoveAll(b.tmp)
	if err := b.build(); err != nil {
		return err
	}
	limits, err := readLimits(filepath.Join("parity", "limits.json"))
	if err != nil {
		return err
	}
	r := &report{dir: o.out, limits: limits}
	wants := func(name string) bool {
		return o.scenes == "" || strings.Contains(","+o.scenes+",", ","+name+",")
	}
	for _, sc := range scene.All() {
		if !wants(sc.Name) {
			continue
		}
		for _, look := range strings.Split(o.looks, ",") {
			if err := b.measure(r, sc, look); err != nil {
				return fmt.Errorf("%s, %s: %w", sc.Name, look, err)
			}
		}
	}
	if wants("tips") {
		for _, look := range strings.Split(o.looks, ",") {
			if err := b.tips(r, look); err != nil {
				return fmt.Errorf("tips, %s: %w", look, err)
			}
		}
	}
	if wants("editing") {
		if err := b.typing(r); err != nil {
			return err
		}
	}
	path, err := r.write()
	if err != nil {
		return err
	}
	fmt.Println(path)
	return nil
}

// bench has the built programs and where they are.
type bench struct {
	options
	tmp   string
	front bool // open windows that look as if in front, in quiet scenes
}

func (b *bench) tool(name string) string { return filepath.Join(b.tmp, name) }

// build compiles the two Swift programs and the gallery. The gallery is
// compiled inside the checkout it measures, by an overlay: nothing is
// written there.
func (b *bench) build() error {
	for _, name := range []string{"ref", "shoot"} {
		if err := command("swiftc", "-swift-version", "5", "-O", "-o", b.tool(name), filepath.Join("parity", name, "main.swift")); err != nil {
			return err
		}
	}
	app, err := filepath.Abs(b.app)
	if err != nil {
		return err
	}
	replace := map[string]string{}
	err = filepath.WalkDir("parity", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".go" {
			return err
		}
		from, err := filepath.Abs(path)
		replace[filepath.Join(app, path)] = from
		return err
	})
	if err != nil {
		return err
	}
	overlay, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		return err
	}
	if err := os.WriteFile(b.tool("overlay.json"), overlay, 0o644); err != nil {
		return err
	}
	if err := command("go", "build", "-C", app, "-o", b.tool("mywhale"), "./cmd/mywhale"); err != nil {
		return err
	}
	return command("go", "build", "-C", app, "-overlay", b.tool("overlay.json"), "-o", b.tool("gallery"), "./parity/gallery")
}

func command(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return fmt.Errorf("%s: %s", name, strings.TrimSpace(string(out)))
		}
		return err
	}
	return nil
}
