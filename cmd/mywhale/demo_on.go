//go:build demo

package main

import (
	"os"
	"strings"

	"github.com/egoist/mygo"
	"github.com/liustack/mywhale/cmd/mywhale/demo"
	"github.com/liustack/mywhale/cmd/mywhale/unseen"
	"github.com/liustack/mywhale/engine"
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
