package app_test

import (
	"cmp"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/gallery"
	"github.com/liustack/mywhale/theme"
)

var noon = time.Date(2026, 12, 25, 10, 24, 0, 0, time.UTC)

// desk 是一个开着的主窗口和它背后的假数据。
type desk struct {
	*ui.Tester
	world *fake.World
	win   *app.Window

	drawn *image.RGBA // 第 frame 帧画出来的样子
	frame int
}

// Image 是这一帧画出来的样子，一帧只画一次，拿到的不能改。整个窗口几百万个点，查竞争时
// 每个点都要记一笔，画一张要一两秒，同一帧量两处就别画两遍。
func (d *desk) Image() *image.RGBA {
	if n := d.Stats().Frames; d.drawn == nil || d.frame != n {
		d.drawn, d.frame = d.Tester.Image(), n
	}
	return d.drawn
}

type setup struct {
	dark    bool
	w, h    float32
	history int
	saved   app.Saved
	still   bool                      // 减弱动态效果
	world   *fake.World               // 接着用这一份，不写就造新的
	lang    string                    // 空的是中文
	gallery bool                      // 看文件走盖满窗口的画廊，不走快速查看
	kinds   func(string) gallery.Kind // 画廊里的文件怎么画，不写就都是一张白图
	heard   func(ui.KeyEvent)         // 听见窗口里谁都没拿走的键
}

func open(t testing.TB, o setup) *desk {
	t.Helper()
	return openWith(t, o, func(*app.Window) {})
}

// openWith 同 open，画第一帧之前先让 dress 接上一些东西。
func openWith(t testing.TB, o setup, dress func(w *app.Window)) *desk {
	t.Helper()
	if o.w == 0 {
		o.w, o.h = theme.WindowWidth, theme.WindowHeight
	}
	world := o.world
	if world == nil {
		world = worldIn(o.lang, o.history)
	}
	d := &desk{world: world, win: app.NewWindow(world.Services(), o.saved)}
	d.win.Peek.Aside = func(f func()) { f() } // 查盘当场做完，画面不看运气
	d.win.Peek.Draw = apptest.Draw
	d.win.PickFolder = func() string { return "/Users/me/文稿/发票" }
	dress(d.win)
	if o.gallery {
		kinds := o.kinds
		if kinds == nil {
			kinds = blankKind
		}
		d.win.UseGallery(gallery.Options{Kinds: kinds})
	}
	view := d.win.View
	if o.heard != nil {
		view = func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).OnKey(func(k ui.KeyEvent) bool { o.heard(k); return false }).Children(d.win.View)
		}
	}
	d.Tester = enter(view, o.w, o.h, o.lang, ui.TesterOptions{Dark: o.dark, ReduceMotion: o.still, Now: noon})
	d.Advance(time.Second)
	t.Cleanup(func() {
		for _, at := range d.DisposedMemos() {
			if strings.Contains(at, "mywhale") {
				t.Errorf("读了已经释放的数据：%s", at)
			}
		}
		d.Close()
	})
	return d
}

// 前一个测试停在英文，中文的窗口里也还是中文的假数据，不然句子长短不一样，量出来的位置就不对。
func TestFakeDataSpeaksTheLanguageOfTheWindow(t *testing.T) {
	for _, show := range map[string]func(lang string) *fake.World{
		"主窗口": func(lang string) *fake.World { return open(t, setup{lang: lang}).world },
		"小窗口": func(lang string) *fake.World { return skillsIn(t, prefsSetup{lang: lang}).world },
	} {
		duty := func(lang string) string { return show(lang).Services().Whales.Whales()[0].Duty }
		if en, zh := duty("en"), duty(""); en == zh {
			t.Errorf("英文窗口后面开中文窗口，里面还是「%s」", zh)
		}
	}
}

// worldIn 是一份说 lang 的假数据，空的是中文。它造出来那一刻是什么语言，里面的话就是什么语言，
// 而语言整个进程只有一份，不先定好，用的就是前一个测试留下的。
func worldIn(lang string, history int) *fake.World {
	tt := ui.NewTester(func() {}, 1, 1)
	defer tt.Close()
	tt.SetLocale(cmp.Or(lang, "zh-CN"))
	return fake.New(func() time.Time { return noon }, history)
}

// enter 开一个窗口。语言、标题栏和倍率都定好了才画 view，和真的应用一样。不然每一样定一次，
// 整个画面就要重新排字、重画一遍，这里的测试开几百个窗口，时间大半花在这上面。lang 空的是中文。
func enter(view func(), w, h float32, lang string, o ui.TesterOptions) *ui.Tester {
	ready := ui.NewSignal(false)
	var size ui.Reader[ui.Size]
	tt := ui.NewTesterWith(func() {
		size = ui.Current().Size()
		ui.DynamicOn(ready.Get, func(ready bool) {
			if ready {
				view()
			}
		})
	}, w, h, o)
	tt.SetLocale(cmp.Or(lang, "zh-CN"))
	tt.SetTitleBar(ui.TitleBar{Height: 52, Left: 78, Bottom: 34, ControlsLeft: 20})
	tt.SetScale(2)
	ready.Set(true)
	newest.Tester, newest.size = tt, size
	return tt
}

// newest 是最后用 enter 开的那个窗口，和它此刻多大。
var newest struct {
	*ui.Tester
	size ui.Reader[ui.Size]
}

// tall 是窗口多高。不是刚用 enter 开的，就得画一张来量，慢得多。
func (d *desk) tall() float32 {
	if d.Tester == newest.Tester {
		return newest.size.Peek().Height
	}
	return float32(d.Image().Bounds().Dy()) / 2
}

// step 让假数据往前走 n 步，每步一帧。
func (d *desk) step(n int) {
	for range n {
		d.world.Step()
		d.Frame()
	}
}

// shoot 在设了 MYWHALE_SHOTS 时把这一刻存成图，给人看。
func (d *desk) shoot(t testing.TB, name string) {
	t.Helper()
	dir := os.Getenv("MYWHALE_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, d.Image()); err != nil {
		t.Fatal(err)
	}
}

// tidy 查这一刻的画面有没有不守规矩的读写：在画的时候写值、不该订阅的地方读了值。
func (d *desk) tidy(t testing.TB) {
	t.Helper()
	for what, got := range map[string][]string{"untracked": d.Untracked(), "owned writes": d.OwnedWrites(), "static effects": d.StaticEffects(), "disposed memos": d.DisposedMemos()} {
		for _, at := range got {
			if strings.Contains(at, "mywhale") { // 框架自己插件里的读法改不了
				t.Errorf("%s: %s", what, at)
			}
		}
	}
}

func TestMainWindowShowsWithoutStrayReads(t *testing.T) {
	for _, dark := range []bool{false, true} {
		d := open(t, setup{dark: dark, history: 40})
		if dark {
			d.shoot(t, "main-dark")
		} else {
			d.shoot(t, "main-light")
		}
		d.tidy(t)
	}
}

// 左栏垫的是自己的底，不透桌面。窗口退到后面，浅色的亮一档。
func TestSidebarHasItsOwnGround(t *testing.T) {
	for _, dark := range []bool{false, true} {
		d := open(t, setup{dark: dark, still: true})
		for _, front := range []bool{true, false} {
			d.SetWindowActive(front)
			d.Advance(settle)
			want := theme.Sidebar
			if !front {
				want = theme.SidebarBehind
			}
			light, black, _ := want.Pair()
			if dark {
				light = black
			}
			if got := d.Image().RGBAAt(8, int(theme.WindowHeight)*2-40); got != (color.RGBA{R: light.R, G: light.G, B: light.B, A: 255}) {
				t.Errorf("深色 %v，在前面 %v：左栏是 %v，应当是 %v", dark, front, got, light)
			}
		}
	}
}

func shots() string { return os.Getenv("MYWHALE_SHOTS") }

// starts 找名字以 name 开头、看得见的一颗按钮、开关或输入框。
func (d *desk) starts(name string) (ui.AccessInfo, bool) {
	for _, a := range d.AccessAll() {
		if strings.HasPrefix(a.Name, name) && a.Bounds.W > 0 && a.Bounds.H > 0 && a.Role != ui.RoleText && a.Role != ui.RoleGroup && a.Role != ui.RoleHeading {
			return a, true
		}
	}
	return ui.AccessInfo{}, false
}
