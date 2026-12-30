package app_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

const downloads = "收拾下载文件夹"

// 对话里那一行带你去那条自动化，自动化删了就说一声，不推进来一张空页。
func TestATrialInTheChatLeadsToItsPage(t *testing.T) {
	d := open(t, setup{still: true, saved: app.Saved{Whale: fake.Main}})
	d.tap(t, downloads)
	d.tap(t, "再试一次")
	d.press(0, ui.KeyEscape)
	const now, over = "正在试「收拾下载文件夹」，什么都不会改。", "试过「收拾下载文件夹」，什么都没改，本来会做 3 件事。"
	if !d.HasText(now) {
		t.Fatalf("对话里没有在试的那一行：%q", d.Texts())
	}
	d.step(70)
	d.Advance(time.Second)
	d.tap(t, over)
	if !d.HasText("试完了，什么都没改。") {
		t.Errorf("点了没去那一页：%q", d.Texts())
	}
	if err := d.world.Services().Routines.Delete(952); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	d.tap(t, over)
	if d.HasText("试完了，什么都没改。") || !d.HasText("这条自动化不在了。") {
		t.Errorf("删了以后点它：%q", d.Texts())
	}
}

// 从表单里先试一次，推进来的是它那一页，停着，正在试。
func TestTryingFromTheForm(t *testing.T) {
	d := open(t, setup{still: true, saved: app.Saved{Whale: fake.Main}})
	d.tap(t, "新建自动化")
	d.Type("早报")
	d.tap(t, "要它做的")
	d.Type("写一份早报")
	d.tap(t, "先试一次，什么都不改")
	if !d.HasText("正在试，什么都不会改。") || !d.HasText("已停用") {
		t.Errorf("没去看它那一页：%q", d.Texts())
	}
}

// 正在试的那一行前面转着圈，字和别的有图标的行一样从 Lead 起。
func TestTheTryingRowKeepsToTheLane(t *testing.T) {
	d := open(t, setup{still: true, h: 1200, saved: app.Saved{Whale: fake.Main}})
	d.tap(t, downloads)
	d.tap(t, "再试一次")
	seen, img := 0, d.Image()
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleStatus && a.Bounds.W == theme.InspectorWidth-2*theme.PanelInset {
			seen++
			if lane := laneOf(img, a.Bounds); lane != "Lead" {
				t.Errorf("字落在「%s」线上", lane)
			}
		}
	}
	if seen != 1 {
		t.Errorf("找到 %d 行正在试的", seen)
	}
}

// TestTourTrials 拍试运行的每一种样子。设了 MYWHALE_SHOTS 才跑。
func TestTourTrials(t *testing.T) {
	tour(t, func(tag string, at func(whale int64, w float32) *desk) {
		d := at(fake.Main, 0)
		d.tap(t, "写日报")
		d.shoot(t, "trial-1-before"+tag)
		d.tap(t, "试一次")
		d.shoot(t, "trial-2-running"+tag)
		d.step(70)
		d.Advance(time.Second)
		d.shoot(t, "trial-3-result"+tag)
		d.Scroll(ui.Point{X: 1100, Y: 420}, 0, 400)
		d.Advance(time.Second)
		d.shoot(t, "trial-4-result-below"+tag)
		d = at(fake.Main, 0)
		d.tap(t, downloads)
		d.shoot(t, "trial-5-turned-off"+tag)
		d = at(fake.Main, 0)
		d.tap(t, "写日报")
		d.tap(t, "编辑…")
		d.shoot(t, "trial-6-form"+tag)
	})
}
