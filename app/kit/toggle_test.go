package kit_test

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// TestToggleSwellsWhileHeld 看按住开关时旋钮鼓到轨道外面，松手拨过去并落回来。
func TestToggleSwellsWhileHeld(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var on *ui.Signal[bool]
		changed := 0
		tt := ui.NewTesterWith(func() {
			theme.Apply(ui.Current())
			on = ui.NewSignal(false)
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas), s.Padding(theme.XL)).Children(func() {
				kit.Toggle(on, "例行任务", func() { changed++ })
			})
		}, 100, 80, ui.TesterOptions{Dark: dark})
		tt.SetScale(2)
		// 旋钮静止时在轨道里，轨道上边一像素的地方是底色。鼓起来以后那里是镜片的边。
		above := func() bool {
			img := tt.Image()
			k := img.Bounds().Dx() / 100
			plain := img.At(2*k, 2*k)
			for y := 28 * k; y < 31*k; y++ {
				if far(img.At(44*k, y), plain) {
					return true
				}
			}
			return false
		}
		tt.Frame()
		if above() {
			t.Fatal("没按的时候旋钮不该伸到轨道外面")
		}
		tt.PressButton(ui.Point{X: 50, Y: 40}, 0, 1)
		tt.Advance(time.Second)
		save(t, tt.Image(), "toggle-held", dark)
		if !above() {
			t.Error("按住时旋钮没有鼓起来")
		}
		if ui.Untrack(on.Get) {
			t.Error("还没松手就拨过去了")
		}
		tt.ReleaseButton(ui.Point{X: 50, Y: 40}, 0)
		tt.Advance(time.Second)
		save(t, tt.Image(), "toggle-on", dark)
		if above() {
			t.Error("松手以后旋钮没有落回来")
		}
		if !ui.Untrack(on.Get) || changed != 1 {
			t.Errorf("松手以后没拨过去，或者叫了 %d 次", changed)
		}
	}
}

func far(a, b interface{ RGBA() (r, g, b, a uint32) }) bool {
	ar, _, _, _ := a.RGBA()
	br, _, _, _ := b.RGBA()
	return max(ar, br)-min(ar, br) > 0x0c00
}

// save 把画面存进 MYWHALE_SHOTS，给人看。
func save(t *testing.T, img image.Image, name string, dark bool) {
	t.Helper()
	dir := os.Getenv("MYWHALE_SHOTS")
	if dir == "" {
		return
	}
	if dark {
		name += "-dark"
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}
