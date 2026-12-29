package app_test

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/whales"
)

// TestTourEditWhale 把编辑一头鲸鱼的小窗口拍下来：有终点的、没有终点的、已归档的，两种语言，深浅两色。给人看，不比对。
func TestTourEditWhale(t *testing.T) {
	if os.Getenv("MYWHALE_SHOTS") == "" {
		t.Skip("要看图才跑")
	}
	done := map[string]string{"zh-Hans": "v1.4.0 的 tag 打好，安装包在 GitHub Releases 上", "en": "v1.4.0 tagged and the installer on GitHub Releases"}
	for _, lang := range []string{"zh-Hans", "en"} {
		for _, dark := range []bool{false, true} {
			tag := "-" + lang + map[bool]string{false: "-light", true: "-dark"}[dark]
			t.Run(tag[1:], func(t *testing.T) {
				apptest.In(t, lang)
				for name, id := range map[string]int64{"end": fake.Release, "ongoing": fake.Accounts, "archived": fake.Builds} {
					d := open(t, setup{still: true, dark: dark, lang: lang, saved: app.Saved{Whale: id}})
					switch name {
					case "end":
						d.world.Counts(id, whales.Proven, done[lang])
					case "ongoing":
						d.world.Counts(id, whales.Kept, "")
					case "archived":
						d.press(ui.Cmd|ui.Ctrl, ui.KeyA)
						d.Advance(8 * time.Second) // 提示条走了
					}
					d.Advance(time.Second)
					d.command(t, "rename")
					d.Advance(5 * time.Second)
					d.shoot(t, "edit-"+name+tag)
				}
			})
		}
	}
}
