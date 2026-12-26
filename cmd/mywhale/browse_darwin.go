package main

import (
	"errors"
	"fmt"
	"os/exec"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// browse opens a page in the browser, whatever application is set to open .html
// files, which is an editor for many.
func browse(path string) error {
	app, err := mygo.Shell.DefaultApp("https://localhost")
	if err != nil {
		return err
	}
	if app.Path == "" {
		return errors.New("no browser")
	}
	if out, err := exec.Command("/usr/bin/open", "-a", app.Path, path).CombinedOutput(); err != nil {
		return fmt.Errorf("open: %w: %s", err, out)
	}
	return nil
}

// commanded reports whether Cmd is down. The window itself does not hear of keys
// while a page in it has the keyboard.
func commanded() bool {
	const cmd = 1 << 20 // NSEventModifierFlagCommand
	return objc.Send[uint64](objc.ID(objc.GetClass("NSEvent")), objc.RegisterName("modifierFlags"))&cmd != 0
}
