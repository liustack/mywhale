package kit_test

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

func sheet(w, h int, c color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	return img
}

// 只留最后一张，晚到的旧画面不算，取不成留着原来的，没有了就收走，也不占地方。
func TestAGlanceShowsTheLastPictureOnly(t *testing.T) {
	var g *kit.Glance
	clicks := 0
	d := ui.NewTesterWith(func() {
		theme.Apply(ui.Current())
		ui.Column().Style(s.Width(400)).Children(func() {
			g = kit.NewGlance()
			g.Draw(func() string { return "画面" }, func() string { return "去看窗口" }, func() { clicks++ })
		})
	}, 400, 600, ui.TesterOptions{ReduceMotion: true})
	t.Cleanup(d.Close)
	got := make(chan error, 9)
	then := func(err error) { got <- err }
	wait := func() (err error) {
		t.Helper()
		// 按真的时间等：带竞态检查时，缩一张大图就要一两秒。
		for start := time.Now(); time.Since(start) < 30*time.Second; {
			d.Advance(10 * time.Millisecond)
			select {
			case err := <-got:
				d.Advance(10 * time.Millisecond)
				return err
			default:
				time.Sleep(time.Millisecond)
			}
		}
		t.Fatal("一直没取到")
		return nil
	}
	tall := func() float32 {
		a, ok := d.AccessByRole(ui.RoleButton, "画面")
		if !ok {
			return 0
		}
		return a.Bounds.W / a.Bounds.H
	}
	if tall() != 0 {
		t.Error("还没有画面就占了地方")
	}
	slow := make(chan struct{})
	g.Fetch(func() (image.Image, error) { <-slow; return sheet(100, 100, color.White), nil }, func(error) { t.Error("旧的还算数") })
	g.Fetch(func() (image.Image, error) { return sheet(4000, 2000, color.White), nil }, then)
	if err := wait(); err != nil || tall() < 1.98 || tall() > 2.02 {
		t.Errorf("画面宽是高的 %v 倍，%v", tall(), err)
	}
	close(slow)
	time.Sleep(20 * time.Millisecond)
	d.Advance(20 * time.Millisecond)
	if tall() < 1.98 {
		t.Error("晚到的旧画面盖住了新的")
	}
	a, _ := d.AccessByRole(ui.RoleButton, "画面")
	d.ClickAt(ui.Point{X: a.Bounds.X + a.Bounds.W/2, Y: a.Bounds.Y + a.Bounds.H/2})
	if clicks != 1 {
		t.Errorf("点了 %d 下", clicks)
	}
	g.Fetch(func() (image.Image, error) { return nil, errors.New("没取成") }, then)
	if err := wait(); err == nil || tall() == 0 {
		t.Errorf("没取成就把原来的收走了：%v", err)
	}
	g.Fetch(func() (image.Image, error) { return nil, nil }, then)
	if err := wait(); err != nil || tall() != 0 {
		t.Errorf("没有画面了还占着：%v", err)
	}
	g.Fetch(func() (image.Image, error) { return sheet(100, 100, color.White), nil }, then)
	wait()
	g.Clear()
	d.Advance(10 * time.Millisecond)
	if tall() != 0 {
		t.Error("收走了还在")
	}
}
