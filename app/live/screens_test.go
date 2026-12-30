package live_test

import (
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// TestScreensInEveryLanguage 把引擎来的话在真窗口里用每种语言各走一遍，设了 MYWHALE_SHOTS 就各拍一张。
// app 里那一份用的是假数据，写好了是什么就是什么，这一份的句子都是这个包现写的。
func TestScreensInEveryLanguage(t *testing.T) {
	if os.Getenv("MYWHALE_SHOTS") != "" {
		was := runtime.GOMAXPROCS(1) // 画图不找帮手：帮手起在 synctest 里面，就永远等不完
		t.Cleanup(func() { runtime.GOMAXPROCS(was) })
	}
	for _, tag := range apptest.Languages {
		screen := func(name string, height float32, before func(r *rig) (whale int64), then func(d *desk)) {
			t.Run(name+"-"+tag, func(t *testing.T) {
				run(t, func(r *rig) {
					apptest.In(t, tag)
					d := &desk{rig: r, saved: app.Saved{Whale: before(r)}}
					d.win = app.NewWindow(d.sv, d.saved)
					d.ui = ui.NewTesterWith(d.win.View, theme.WindowWidth, height, ui.TesterOptions{Now: time.Now()})
					defer d.shut()
					d.ui.SetLocale(tag)
					d.pass(time.Second)
					then(d)
				})
			})
		}
		// 一屏装下一整段对话，看有没有挤坏的。
		screen("live-talk", 2600, func(r *rig) int64 { blue, _, _ := busyDays(r); return blue }, func(d *desk) {
			d.shows(locales.OutcomeStopped("Clean"))
			d.shoot("live-talk-" + tag)
		})
		screen("live-list", theme.WindowHeight, func(r *rig) int64 { // 停了的，等你批准的
			id, other, third := r.NewWhale("Blue", ""), r.NewWhale("Bai", ""), r.NewWhale("Coral", "")
			r.Dsh.Play(other, func(t *enginetest.Turn) { t.Pause(time.Hour) })
			r.send(other, "Go on")
			r.must(r.sv.Conversations.Stop(other))
			r.Dsh.Play(third, func(t *enginetest.Turn) { t.Do("bash", `{"command":"rm -r build"}`, "Clear out the old build") })
			r.send(third, "Clean up")
			r.send(id, "And you?")
			return id
		}, func(d *desk) { d.shoot("live-list-" + tag) })
		screen("live-silent", theme.WindowHeight, func(r *rig) int64 { // 问了两次，模型一个字都没回
			id := r.NewWhale("Blue", "")
			silent := func(t *enginetest.Turn) { t.Think("…") }
			r.Dsh.Play(id, silent, silent)
			r.send(id, "Are you there?")
			return id
		}, func(d *desk) {
			d.shows(locales.HealthNoAnswer())
			d.shoot("live-silent-" + tag)
		})
		asks := map[string]func(t *enginetest.Turn){
			"run": func(t *enginetest.Turn) {
				t.Do("bash", `{"command":"brew install ffmpeg"}`, "escalate sandbox to danger-full-access: Needed to cut the video")
			},
			"delete": func(t *enginetest.Turn) {
				t.Do("bash", `{"command":"find .cache/build -mtime +30 -delete"}`, "The disk is full, and the build needs room")
			},
			"delete-more": func(t *enginetest.Turn) {
				t.Do("bash", `{"command":"git reset --hard && git clean -fdx && rm -rf build dist .cache tmp out \"$TMPDIR/old\""}`, "Start over from a clean copy")
			},
			"delete-unseen": func(t *enginetest.Turn) {
				t.Do("bash", `{"command":"while read -r old; do rm -rf \"releases/$old\"; done < old.txt"}`, "The disk is full, and the build needs room")
			},
			"write": func(t *enginetest.Turn) {
				t.Do("write", `{"file_path":"report.md","content":"# Week 52\nAll done\n"}`, "Write the report down")
			},
			"tool": func(t *enginetest.Turn) { t.Do("web_magic", `{"q":"x"}`, "Look it up") },
			"folder": func(t *enginetest.Turn) {
				t.Ours("folder_request", map[string]any{"path": "/Users/Shared", "reason": "The invoices are there"})
			},
			"whale": func(t *enginetest.Turn) {
				t.Ours("whale_propose", map[string]any{"codename": "Bai", "duty": "Accounts", "message": "Accounts"})
			},
		}
		for name, ask := range asks {
			screen("live-asks-"+name, theme.WindowHeight, func(r *rig) int64 {
				id := r.NewWhale("Blue", "Reports")
				r.Dsh.Play(id, ask)
				r.send(id, "Go on")
				return id
			}, func(d *desk) {
				r := d.sv.Pending.Items()[0].Request
				if r.Goal != nil { // 新目标的卡片上是两格，写着它的是左栏那一行
					d.shows(r.Label())
				} else {
					d.shows(r.Title)
				}
				d.shoot("live-asks-" + name + "-" + tag)
			})
		}
	}
}

func (d *desk) shoot(name string) {
	d.T.Helper()
	dir := os.Getenv("MYWHALE_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		d.T.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, d.ui.Image()); err != nil {
		d.T.Fatal(err)
	}
}
