package app_test

import (
	"testing"
	"time"

	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// narrow 是字最大的最小窗口，胶囊里写不下是哪一件。
func narrow() setup {
	largest := theme.TextSizes[len(theme.TextSizes)-1]
	return setup{w: theme.WindowMinWidth, h: theme.WindowMinHeight, saved: app.Saved{TextSize: largest}, still: true, lang: "en"}
}

// 胶囊里写不下是哪一件时，各说各的那件事：说做成了的、卡住的、没守住的都不是在等你批准。
func TestANarrowCapsuleSaysWhatKindOfThingWaits(t *testing.T) {
	for _, c := range []struct {
		name, want string
		whale      int64
		say        func(w *fake.World)
	}{
		{"reached", "Says it’s done", fake.Tokyo, func(w *fake.World) { w.ClaimDone(fake.Tokyo, "都订好了", false) }},
		{"stuck", "Stuck", fake.Tokyo, func(w *fake.World) { w.Stuck(fake.Tokyo, "订酒店要填护照号", "", false, false) }},
		{"missed", "Slipped", fake.Accounts, func(w *fake.World) { w.Stuck(fake.Accounts, "12 月 5 号前没对上账", "", true, false) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			apptest.In(t, "en")
			d := calm(t, narrow(), c.whale)
			c.say(d.world)
			d.Advance(time.Second)
			if !d.HasText(c.want) || d.HasText("Needs approval") {
				t.Errorf("胶囊里应当写「%s」：%q", c.want, d.Texts())
			}
		})
	}
}
