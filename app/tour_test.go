package app_test

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/health"
)

// TestTour 把每一种画面都拍一张，给人看，不比对。设了 MYWHALE_SHOTS 才跑。
func TestTour(t *testing.T) {
	if os.Getenv("MYWHALE_SHOTS") == "" {
		t.Skip("要看图才跑")
	}
	for _, dark := range []bool{false, true} {
		tag := map[bool]string{false: "-light", true: "-dark"}[dark]
		at := func(whale int64) *desk {
			return open(t, setup{dark: dark, history: 60, saved: app.Saved{Whale: whale}})
		}
		mid := ui.Point{X: 620, Y: 420}

		d := at(fake.Main)
		for i, by := range []float32{0, 620, 620, 620, 620} {
			d.Scroll(mid, 0, -by)
			d.Advance(400 * time.Millisecond)
			d.shoot(t, "main-"+string(rune('1'+i))+tag)
		}
		for name, id := range map[string]int64{"writer": fake.Writer, "scout": fake.Scout, "ledger": fake.Ledger, "keeper": fake.Keeper, "linguist": fake.Linguist, "newborn": fake.Newborn} {
			at(id).shoot(t, name+tag)
		}
		d = at(fake.Main)
		d.win.Go(0)
		d.Advance(time.Second)
		d.shoot(t, "inbox"+tag)
		d.Key(ui.Cmd, ui.KeyK)
		d.Advance(time.Second)
		d.shoot(t, "jump"+tag)
		d.Type("说明")
		d.Advance(time.Second)
		d.shoot(t, "jump-typed"+tag)
		d = at(fake.Main)
		d.Key(ui.Cmd, ui.KeyN)
		d.Type("守门员")
		d.Advance(time.Second)
		d.shoot(t, "new"+tag)
		d = at(fake.Main)
		d.Key(ui.Cmd, ui.KeyF)
		d.Type("发布说明")
		d.Advance(time.Second)
		d.shoot(t, "find"+tag)
		for _, p := range []health.Problem{health.Missing, health.SignedOut, health.Offline, health.OutOfCredit, health.ModelError, health.NoMemory} {
			d = at(fake.Linguist)
			d.world.SetProblem(p)
			d.Advance(time.Second)
			d.shoot(t, "sick-"+string(p)+tag)
		}
		d = at(fake.Main)
		d.Resize(900, 700)
		d.Advance(time.Second)
		d.shoot(t, "narrow"+tag)
		d.Key(ui.Cmd|ui.Alt, ui.KeyI)
		d.Advance(time.Second)
		d.shoot(t, "narrow-over"+tag)
		d.Key(ui.Cmd|ui.Alt, ui.KeyI)
		d.Resize(600, 700)
		d.Advance(time.Second)
		d.shoot(t, "slim"+tag)
		d = at(fake.Scout)
		d.Key(ui.Cmd|ui.Alt, ui.KeyS)
		d.Key(ui.Cmd|ui.Alt, ui.KeyI)
		d.SetWindowActive(false)
		d.Type("先看第 14 篇，\n剩下的明天再说")
		d.Advance(time.Second)
		d.shoot(t, "folded"+tag)
	}
}
