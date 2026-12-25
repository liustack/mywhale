package app_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// middles 是胶囊和对话各自的中线。对话看的是那张审批卡片，它和输入区一样宽。
func (d *desk) middles(t *testing.T) (capsule, talk float32) {
	t.Helper()
	for _, a := range d.AccessAll() {
		switch {
		case a.Role == ui.RoleButton && strings.HasSuffix(a.Name, "右栏"):
			capsule = center(a.UnclippedBounds).X
		case a.Role == ui.RoleGroup && a.Name == "等你批准：把发布渠道换成 stable":
			talk = center(a.UnclippedBounds).X
		}
	}
	if capsule == 0 || talk == 0 {
		t.Fatalf("胶囊在 %v，对话在 %v，有一样没找到", capsule, talk)
	}
	return capsule, talk
}

// 右栏开合的每一帧胶囊都不动。右栏开着时，胶囊和对话在一条中线上。
// 对话一侧空得下整个右栏的窗口（默认的栏宽下是 1536 起），对话也一动不动，右栏开在空地上。
func TestInspectorOpensBesideTheTalk(t *testing.T) {
	for _, c := range []struct {
		width, capsule float32
		still          bool // 对话动不动
	}{{1240, 604, false}, {1400, 764, false}, {1536, 900, true}, {1720, 992, true}} {
		for _, shut := range []bool{false, true} {
			d := open(t, setup{w: c.width, h: theme.WindowHeight, saved: app.Saved{Whale: fake.Main, HideInspector: shut}})
			_, was := d.middles(t)
			slide := func() {
				t.Helper()
				last := was
				for i := range 60 {
					d.Frame()
					capsule, talk := d.middles(t)
					if capsule != c.capsule {
						t.Fatalf("宽 %v，第 %d 帧胶囊在 %v，应当一直在 %v", c.width, i, capsule, c.capsule)
					}
					if c.still && talk != was {
						t.Fatalf("宽 %v，第 %d 帧对话从 %v 挪到了 %v", c.width, i, was, talk)
					}
					if abs(talk-last) > 24 {
						t.Fatalf("宽 %v，第 %d 帧对话从 %v 跳到了 %v", c.width, i, last, talk)
					}
					last = talk
				}
				if capsule, talk := d.middles(t); d.HasText("催问邮件.md") && capsule != talk {
					t.Errorf("宽 %v，右栏开着，胶囊在 %v，对话在 %v", c.width, capsule, talk)
				}
			}
			d.Key(ui.Cmd|ui.Alt, ui.KeyI)
			slide()
			_, was = d.middles(t)
			d.Key(ui.Cmd|ui.Alt, ui.KeyI)
			slide()
			d.Close()
		}
	}
}

// 拖窗口的边、收左栏的时候，胶囊跟着匀着走，不在哪个宽度上突然跳一截。
func TestCapsuleGlidesAsTheWindowGrows(t *testing.T) {
	d := open(t, setup{w: 1100, h: theme.WindowHeight})
	was, _ := d.middles(t)
	for w := float32(1104); w <= 1720; w += 4 {
		d.Resize(w, theme.WindowHeight)
		d.Frame()
		now, _ := d.middles(t)
		if now-was < 0 || now-was > 4 {
			t.Fatalf("窗口从 %v 拉到 %v，胶囊从 %v 到了 %v", w-4, w, was, now)
		}
		was = now
	}
	d.Resize(1400, theme.WindowHeight)
	d.Frame()
	was, _ = d.middles(t)
	d.Key(ui.Cmd|ui.Alt, ui.KeyS)
	for i := range 60 {
		d.Frame()
		now, _ := d.middles(t)
		if abs(now-was) > 24 {
			t.Fatalf("收左栏第 %d 帧，胶囊从 %v 跳到了 %v", i, was, now)
		}
		was = now
	}
}
