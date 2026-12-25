package whales_test

import (
	"fmt"
	"image"
	"testing"
	"time"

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
