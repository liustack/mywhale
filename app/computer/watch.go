package computer

import (
	"image"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Deed 是它用电脑的这一刻在做哪一类事。
type Deed string

const (
	Opening   Deed = "open"
	Reading   Deed = "look"
	Clicking  Deed = "click"
	Typing    Deed = "type"
	Selecting Deed = "select"
	Scrolling Deed = "scroll"
	Dragging  Deed = "drag"
	Pointing  Deed = "point"
)

var deeds = map[Deed]func() string{
	Opening: locales.ComputerOpening, Reading: locales.ComputerReading, Clicking: locales.ComputerClicking, Typing: locales.ComputerTyping,
	Selecting: locales.ComputerSelecting, Scrolling: locales.ComputerScrolling, Dragging: locales.ComputerDragging, Pointing: locales.ComputerPointing,
}

// At 是正在用电脑的那头鲸鱼，同一时刻只有一头。谁都没在用就是零值。
type At struct {
	Whale int64
	App   string // 在哪个应用里，头一个应用打开之前空着
	Doing Deed   // 空着就是说不上来
	// Picture 是它最近一次自己看到的画面是第几张，没看过就是 0。
	Picture int64
}

// Line 是胶囊和左栏里的那一句。
func (a At) Line() string {
	if a.App == "" {
		return locales.ComputerUsing()
	}
	return locales.ComputerUsingApp(a.App)
}

func (a At) doing() string {
	if say, ok := deeds[a.Doing]; ok {
		return say()
	}
	return ""
}

// Desk 是此刻谁在用电脑。
type Desk interface {
	At() At
	// Picture 取第几张画面，要等一会儿。它又看了别的，或者用完了，就是 nil。
	Picture(n int64) (image.Image, error)
	Watch(fn func()) (stop func())
}

// Panel 是右栏里的那一组：在哪个应用里，这一步在做什么，和它最近一次看到的画面。
// 这头鲸鱼没在用电脑就不出现。
func Panel(d Desk, whale int64) {
	at := kit.Follow(d.Watch, func() At {
		if a := d.At(); a.Whale == whale {
			return a
		}
		return At{}
	})
	shot := ui.NewSignal[*ui.Bitmap](nil)
	c := ui.Current()
	fetch := func(n, _ int64) {
		if n == 0 { // 换了一个应用，或者用完了
			shot.Set(nil)
			return
		}
		go func() {
			img, err := d.Picture(n)
			if err != nil || img == nil {
				return // 画面只是给你看一眼，取不到就只有字
			}
			c.Post(func() {
				if at.Peek().Picture == n {
					shot.Set(ui.NewBitmap(img))
				}
			})
		}()
	}
	if n := at.Peek().Picture; n != 0 {
		fetch(n, 0)
	}
	ui.Watch(func() int64 { return at.Get().Picture }, fetch)
	ui.Show(func() bool { return at.Get().Whale != 0 }, func() {
		kit.Block(locales.SettingsComputer(), "", func() {
			kit.Still(theme.Row, func() {
				kit.Two(func() {
					ui.Text(func() string { return orReady(at.Get().App) }).Style(theme.Body, theme.OneLine)
				}, func() {
					ui.Show(func() bool { return at.Get().doing() != "" }, func() {
						ui.Text(func() string { return at.Get().doing() }).Style(theme.Note, theme.OneLine)
					})
				})
			}).Style(kit.TallWhen(func() bool { return at.Get().doing() != "" })).Role(ui.RoleStatus).Label(func() string { a := at.Get(); return kit.Say(orReady(a.App), a.doing()) })
			ui.DynamicOn(shot.Get, func(pic *ui.Bitmap) {
				if pic == nil {
					return
				}
				w, h := ui.ImageSize(pic)
				kit.Inset(func() {
					// 图片自己会要它像素那么高，外面这个框按宽度定高。
					ui.Box().Style(s.Width(s.Fill), s.AspectRatio(w/h), s.Position(s.Relative), s.Overflow(s.Clip), s.Radius(theme.RadiusSmall)).Children(func() {
						ui.Image(pic).Fit(ui.Contain).Style(s.Position(s.Absolute), s.Insets(0), s.Width(s.Fill), s.Height(s.Fill)).
							Role(ui.RoleImage).Label(func() string { return locales.ComputerPicture(at.Get().App) })
					})
				}).Style(s.PaddingBottom(theme.MD))
			})
		})
	})
}

func orReady(app string) string {
	if app == "" {
		return locales.ComputerGettingReady()
	}
	return app
}
