package app_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// thing 是「一头鲸鱼管一件事」那几屏：空白页、接事、归档。数注意力、每种语言走一遍、出图都用这一份。
type thing struct {
	name, file string
	// own 是这一屏自己带着几件要你定的事。
	own  int
	show func(t testing.TB, o setup) *desk
}

// bare 是第一次打开的窗口。
func bare(t testing.TB, o setup) *desk {
	o.world = fake.Empty(func() time.Time { return noon })
	return open(t, o)
}

// calm 是平常的一天，停在一头鲸鱼那里。
func calm(t testing.TB, o setup, whale int64) *desk {
	if o.world == nil {
		o.world = fake.Calm(func() time.Time { return noon }, 40)
	}
	o.saved = app.Saved{Whale: whale}
	return open(t, o)
}

// started 是空白页上发出了第一句。
func started(t testing.TB, o setup) *desk {
	d := calm(t, o, fake.Main)
	d.press(ui.Cmd, ui.KeyN)
	d.Type("想学会做天然酵种面包，从养酵种开始")
	d.press(0, ui.KeyEnter)
	return d
}

func things() []thing {
	return []thing{
		{name: "头一次打开", file: "first", show: bare},
		{name: "空白页", file: "blank", show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Main)
			d.press(ui.Cmd, ui.KeyN)
			return d
		}},
		{name: "空白页，写了字", file: "blank-typed", show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Main)
			d.press(ui.Cmd, ui.KeyN)
			d.Type("想学会做天然酵种面包，从养酵种开始")
			return d
		}},
		{name: "发出第一句在等", file: "joining", show: started},
		{name: "小鲸提议新开一头", file: "proposed", own: 1, show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Main)
			d.world.Propose()
			return d
		}},
		{name: "同意了新开一头", file: "agreed", show: func(t testing.TB, o setup) *desk {
			d := calm(t, o, fake.Main)
			d.world.Propose()
			d.Advance(time.Second)
			d.press(ui.Cmd, ui.KeyEnter)
			return d
		}},
	}
}

// 这几屏在每种语言、浅色深色、字最大的最小窗口里都画得出来，画的时候不乱读乱写。
func TestTheThingsScreens(t *testing.T) {
	largest := theme.TextSizes[len(theme.TextSizes)-1]
	for _, th := range things() {
		for _, tag := range apptest.Languages {
			for _, o := range []struct {
				name string
				setup
			}{{"light", setup{}}, {"dark", setup{dark: true}}, {"small", setup{w: theme.WindowMinWidth, h: theme.WindowMinHeight}}} {
				t.Run(th.name+"/"+tag+"/"+o.name, func(t *testing.T) {
					apptest.In(t, tag)
					ui.NewTester(func() {}, 1, 1).Close() // 上一张图的界面定过的语言还记着，清掉
					o.lang, o.still = tag, true
					d := th.show(t, o.setup)
					if o.name == "small" {
						for d.win.Text.Peek() < largest {
							d.press(ui.Cmd, ui.KeyEqual)
						}
					}
					d.Advance(time.Second)
					d.shoot(t, th.file+"-"+tag+"-"+o.name)
					d.tidy(t)
				})
			}
		}
	}
}
