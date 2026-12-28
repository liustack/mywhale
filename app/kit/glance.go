package kit

import (
	"image"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"

	"github.com/liustack/mywhale/theme"
)

// Glance 是右栏里鲸鱼此刻对着的那张画面：它在操作的应用，它开着的网页。只留最后一张，只在内存里。
type Glance struct {
	c    *ui.Context
	pic  *ui.Signal[*ui.Bitmap]
	last int // 第几次去取的
}

// NewGlance 在画它的地方叫，那里没了它也没了。
func NewGlance() *Glance {
	g := &Glance{c: ui.Current(), pic: ui.NewSignal[*ui.Bitmap](nil)}
	ui.OnCleanup(func() { g.last++ })
	return g
}

// Fetch 另起一个协程用 get 取一张，get 里不能读界面的信号。取来了换上，没有画面就收走，取不成留着原来的。
// 晚叫的算数，中间 Clear 过也不算，不算的不叫 then。
func (g *Glance) Fetch(get func() (image.Image, error), then func(error)) {
	g.last++
	n := g.last
	go func() {
		img, err := get()
		var pic *ui.Bitmap
		if err == nil && img != nil {
			pic = ui.NewBitmap(shrunk(img))
		}
		g.c.Post(func() {
			if g.last != n {
				return
			}
			if err == nil {
				g.pic.Set(pic)
			}
			then(err)
		})
	}()
}

// Clear 收走画面，还在路上的也不要了。
func (g *Glance) Clear() {
	g.last++
	g.pic.Set(nil)
}

// shrunk 把画面缩到右栏最宽时也够清楚的大小。屏幕那么大的一张，画在这么小的地方白占内存。
func shrunk(img image.Image) image.Image {
	const most = int(theme.InspectorMost) * 2 // 高分屏一个点两个像素
	at := img.Bounds()
	if at.Dx() <= most {
		return img
	}
	out := image.NewRGBA(image.Rect(0, 0, most, max(at.Dy()*most/at.Dx(), 1)))
	draw.BiLinear.Scale(out, out.Bounds(), img, at, draw.Src, nil)
	return out
}

// Draw 画在一组的底板里，和它一样宽，整张不裁。没有画面就什么都不占。换一张时还是原来那个框，正点着也不丢。
// do 是点了做什么，nil 就点不动。
func (g *Glance) Draw(label, tip func() string, do func()) {
	ui.Show(func() bool { return g.pic.Get() != nil }, func() {
		Inset(func() {
			box := ui.Box()
			if do != nil {
				box = RingInside(ui.ButtonBase().Label(label).Tooltip(tip).OnClick(do))
			}
			// 图片自己会要它像素那么高，外面这个框按宽度定高。
			box.Style(s.Width(s.Fill), s.AspectRatio(func() float32 {
				if pic := g.pic.Get(); pic != nil {
					w, h := ui.ImageSize(pic)
					return w / h
				}
				return 1
			}), s.Position(s.Relative), s.Overflow(s.Clip), s.Radius(theme.RadiusSmall)).Children(func() {
				ui.Image(func() ui.ImageSource {
					if pic := g.pic.Get(); pic != nil {
						return pic
					}
					return nil
				}).Fit(ui.Contain).Style(s.Position(s.Absolute), s.Insets(0), s.Width(s.Fill), s.Height(s.Fill)).Role(ui.RoleImage).Label(label)
			})
		}).Style(s.PaddingBottom(theme.MD))
	})
}
