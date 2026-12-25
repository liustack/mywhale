package app_test

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/theme"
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
		for _, p := range []health.Problem{health.Missing, health.SignedOut, health.Offline, health.OutOfCredit, health.ModelError, health.NoMemory,
			health.RateLimited, health.ServerError, health.Uploaded, health.WhaleBroken, health.NoSearch, health.NoNotices} {
			d = at(fake.Linguist)
			if p.Alone() {
				d = at(fake.Ledger)
			}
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

// TestTourInAction 拍正在发生的事：发送中、没发出去、在想、流式、正在停、展开、确认、拖文件。
func TestTourInAction(t *testing.T) {
	if os.Getenv("MYWHALE_SHOTS") == "" {
		t.Skip("要看图才跑")
	}
	for _, dark := range []bool{false, true} {
		tag := map[bool]string{false: "-light", true: "-dark"}[dark]
		at := func(whale int64) *desk {
			return open(t, setup{dark: dark, history: 60, saved: app.Saved{Whale: whale}})
		}
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Error(err)
			}
		}
		beat := 500 * time.Millisecond

		d := at(fake.Keeper)
		d.Type("把上周失败的构建按原因分一下，磁盘满的单独列")
		d.Advance(beat)
		d.shoot(t, "act-typing"+tag)
		d.Key(0, ui.KeyEnter)
		d.Advance(200 * time.Millisecond)
		d.shoot(t, "act-sending"+tag)
		d.step(22)
		d.Advance(beat)
		d.shoot(t, "act-thinking"+tag)
		d.step(60)
		d.shoot(t, "act-streaming"+tag)
		d.Type("先等等")
		d.Advance(beat)
		d.shoot(t, "act-interrupt"+tag)
		must(d.Click("停下"))
		d.Advance(beat)
		d.shoot(t, "act-stopping"+tag)
		d.step(40)
		d.Advance(beat)
		d.shoot(t, "act-stopped"+tag)

		d = at(fake.Keeper)
		d.world.RefuseNext()
		d.Type("今晚多看一次")
		d.Key(0, ui.KeyEnter)
		d.step(30)
		d.Advance(beat)
		d.shoot(t, "act-unsent"+tag)

		d = at(fake.Ledger)
		must(d.Click("读了 1 个文件，有一步没成"))
		d.Advance(beat)
		d.shoot(t, "act-steps"+tag)

		d = at(fake.Main)
		d.Scroll(ui.Point{X: 1100, Y: 420}, 0, 400)
		d.Advance(beat)
		must(d.Click("周报用中文写，不超过一屏"))
		d.Advance(beat)
		d.shoot(t, "act-memory"+tag)
		must(d.Click("忘掉"))
		d.Advance(beat)
		d.shoot(t, "act-forgot"+tag)

		d = at(fake.Main)
		d.Key(ui.Cmd, ui.KeyEnter)
		d.Advance(beat)
		d.shoot(t, "act-approved"+tag)
		d.DragFiles(ui.Point{X: 620, Y: 400})
		d.Advance(beat)
		d.shoot(t, "act-drop"+tag)

		d = at(fake.Linguist)
		must(d.RightClick("README 的英文版译好了"))
		must(d.ChooseMenuItem("删掉译员…"))
		d.Advance(beat)
		d.shoot(t, "act-delete"+tag)

		v := &app.Settings{Summon: ui.NewSignal(ui.KeyShortcut{Mods: ui.Alt, Key: ui.KeySpace}), Login: ui.NewSignal(true),
			SetSummon: func(ui.KeyShortcut) error { return nil }, SetLogin: func(bool) error { return nil }, Recording: func(bool) {}, Text: ui.NewSignal[float32](theme.SizeBody)}
		sd := &desk{Tester: ui.NewTesterWith(v.View, theme.SettingsWidth, v.Height(), ui.TesterOptions{Dark: dark})}
		sd.SetLocale("zh-CN")
		sd.SetScale(2)
		sd.Advance(time.Second)
		sd.shoot(t, "settings"+tag)
		sd.Close()
	}
}

// TestTourText 拍每一档字号，看有没有哪里挤坏。
func TestTourText(t *testing.T) {
	if os.Getenv("MYWHALE_SHOTS") == "" {
		t.Skip("要看图才跑")
	}
	for i, size := range theme.TextSizes {
		tag := "-" + string(rune('0'+i))
		d := open(t, setup{history: 40, saved: app.Saved{TextSize: size}})
		d.shoot(t, "text-main"+tag)
		d.Scroll(ui.Point{X: 620, Y: 420}, 0, -1200)
		d.Advance(time.Second)
		d.shoot(t, "text-back"+tag)
		d = open(t, setup{history: 40, saved: app.Saved{TextSize: size, Whale: fake.Writer}})
		d.shoot(t, "text-writer"+tag)
		d.Key(ui.Cmd, ui.KeyK)
		d.Advance(time.Second)
		d.shoot(t, "text-jump"+tag)
	}
}

// TestTourMotion 把几个动效一帧一帧拍下来，每帧 16 毫秒。
func TestTourMotion(t *testing.T) {
	if os.Getenv("MYWHALE_SHOTS") == "" {
		t.Skip("要看图才跑")
	}
	film := func(d *desk, name string, every int) {
		for i := range 9 {
			d.shoot(t, "film-"+name+"-"+string(rune('0'+i)))
			for range every {
				d.Frame()
			}
		}
	}
	d := open(t, setup{history: 40})
	d.Key(ui.Cmd|ui.Alt, ui.KeyI)
	film(d, "panel", 3)
	d = open(t, setup{history: 40})
	d.Key(ui.Cmd, ui.KeyEnter)
	film(d, "approve", 3)
	d = open(t, setup{history: 40, saved: app.Saved{Whale: fake.Keeper}})
	d.Type("今晚多看一次")
	d.Advance(time.Second)
	d.Key(0, ui.KeyEnter)
	film(d, "send", 2)
	d = open(t, setup{history: 40})
	d.Type("等")
	film(d, "morph", 1)
}
