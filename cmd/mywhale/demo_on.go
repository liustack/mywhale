//go:build demo

package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/liustack/mywhale/cmd/mywhale/demo"
	"github.com/liustack/mywhale/cmd/mywhale/unseen"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/update"
)

func pretender() (engine.Harness, error) { return demo.New(), nil }

// rehearsal 是在谁也看不见的窗口里把这个应用自己查一遍，看到的写进 MYWHALE_UNSEEN 说的文件夹，查完就退出。
// 没说就是 nil。它换一个名字，不进程序坞，也从不到最前面，所以用户开着的那个和手上的事都不受影响。
func rehearsal() func(*desk) {
	out := os.Getenv("MYWHALE_UNSEEN")
	if out == "" {
		return nil
	}
	mygo.App.SetName(unseen.Name)
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	steps := strings.Fields(os.Getenv("MYWHALE_UNSEEN_STEPS"))
	if len(steps) == 0 {
		steps = unseen.Tour()
	}
	return func(d *desk) { unseen.Run(d.win, d.model, d.sv, out, steps) }
}

// pretendUpdates 在 MYWHALE_UNSEEN_UPDATE 说了演哪一种时，给 p 装上演的更新：next 有新版，latest 没有，
// off 连不上，done 是刚从上一版更新上来。平常演示没有更新这回事。
func pretendUpdates(p *plan) error {
	play := os.Getenv("MYWHALE_UNSEEN_UPDATE")
	if play == "" {
		return nil
	}
	if play == "done" {
		p.launch, play = &update.Launch{Updated: "0.1.1"}, "latest"
	}
	dir := filepath.Join(string(p.data), "pretended")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	var err error
	if p.updates, err = demo.Updates(dir, play); err == nil {
		p.updates.Quit = mygo.App.Quit
	}
	return err
}
