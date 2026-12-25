package whales_test

import (
	"fmt"
	"image"
	"image/color"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	_ "github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/avatar"
	"github.com/liustack/mywhale/theme"
)

func face(name string, st *ui.Signal[whales.State]) *ui.Tester {
	tt := ui.NewTester(func() { whales.Face(whales.NewLook(name, nil), name, st.Get, theme.FaceRow) }, theme.FaceRow, theme.FaceRow)
	tt.SetScale(2)
	return tt
}

func differ(a, b *image.RGBA) int {
	n := 0
	for i := range a.Pix {
		if d := int(a.Pix[i]) - int(b.Pix[i]); d > 24 || d < -24 {
			n++
		}
	}
	return n
}

func TestEveryStateLooksDifferentWithoutMotion(t *testing.T) {
	shots := map[whales.State]*image.RGBA{}
	for _, st := range []whales.State{whales.Idle, whales.Thinking, whales.Working, whales.Waiting, whales.Blocked, whales.Done} {
		tt := face("小鲸", ui.NewSignal(st))
		tt.SetReduceMotion(true)
		tt.Advance(time.Second)
		img := tt.Image()
		for other, was := range shots {
			if n := differ(img, was); n < 40 {
				t.Errorf("%s 和 %s 太像，只差 %d 处", st, other, n)
			}
		}
		shots[st] = img
	}
}

func TestStateChangeSwimsRatherThanJumps(t *testing.T) {
	st := ui.NewSignal(whales.Idle)
	tt := face("小鲸", st)
	tt.Advance(time.Second)
	before := tt.Image()
	st.Set(whales.Blocked)
	tt.Frame()
	tt.Frame()
	early := differ(before, tt.Image())
	tt.Advance(time.Second)
	if late := differ(before, tt.Image()); early >= late {
		t.Fatalf("刚换状态就差了 %d 处，停下来差 %d 处，应当是慢慢过去的", early, late)
	}
	if tt.Animating() {
		t.Error("被卡住的鲸鱼不该一直在动")
	}
}

func TestNewWhalesPickWatersNobodyUses(t *testing.T) {
	seas := avatar.AllSeas()
	var looks []whales.Look
	seen := map[avatar.Sea]bool{}
	for i := range seas {
		l := whales.NewLook(fmt.Sprintf("第 %d 头", i+1), looks)
		if seen[l.Sea] {
			t.Errorf("一共 %d 片水，第 %d 头就用了别人的 %s", len(seas), i+1, l.Sea)
		}
		seen[l.Sea] = true
		looks = append(looks, l)
	}
	if l := whales.NewLook("多出来的一头", looks); l.Sea == "" {
		t.Error("用完了也得有底色")
	}
}

// 大头像右上角的小标：在等你和被卡住都是橙的，忙完了没有，什么时候都没有红的。
func TestTheBigFaceWearsWhatItsWhaleNeeds(t *testing.T) {
	colored := func(st whales.State, near color.RGBA) (n int) {
		tt := ui.NewTester(func() {
			theme.Apply(ui.Current())
			ui.Box().Style(s.Padding(theme.LG)).Children(func() {
				whales.Face(whales.NewLook("小鲸", nil), "小鲸", func() whales.State { return st }, theme.FaceBig)
			})
		}, 110, 110)
		defer tt.Close()
		tt.Advance(time.Second)
		img := tt.Image()
		off := func(a, b uint8) bool { d := int(a) - int(b); return d < -6 || d > 6 }
		for y := range img.Bounds().Dy() {
			for x := range img.Bounds().Dx() {
				if c := img.RGBAAt(x, y); !off(c.R, near.R) && !off(c.G, near.G) && !off(c.B, near.B) {
					n++
				}
			}
		}
		return n
	}
	orange, red := color.RGBA{255, 141, 40, 255}, color.RGBA{255, 56, 60, 255}
	for _, c := range []struct {
		st          whales.State
		orange, red bool
	}{{whales.Waiting, true, false}, {whales.Blocked, true, false}, {whales.Done, false, false}} {
		if o, r := colored(c.st, orange) > 80, colored(c.st, red) > 80; o != c.orange || r != c.red {
			t.Errorf("%s：橙标 %v，红标 %v", c.st, o, r)
		}
	}
}
