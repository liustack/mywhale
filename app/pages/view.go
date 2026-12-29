package pages

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/gallery"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// View draws the page that is open over the whole of the box around it, the
// toolbar's row included: the page's head is all of that row.
func (v *Viewer) View() {
	v.c, v.quit = ui.Current(), false // another language draws the window anew
	ui.OnCleanup(v.Drop)
	// The box is always there, and how large it is asked for with it, so that it
	// is known as a page opens: asked for first then, it is nothing until the
	// frame after, which comes late on a page's way out of its picture.
	room := ui.Box().PassThrough(func() bool { return v.now.Get() == nil }).Style(s.Position(s.Absolute), s.Insets(0), s.Overflow(s.Clip))
	size := room.Size()
	room.Children(func() {
		ui.DynamicOn(v.now.Get, func(it *visit) {
			if it != nil {
				v.draw(it, room, size)
			}
		})
	})
}

// draw is one page: the paper that hides the conversation, the page itself on its
// way from its picture to the whole of the room, and the bar.
func (v *Viewer) draw(it *visit, room ui.Element, size ui.Reader[ui.Size]) {
	whole := func() ui.Rect {
		foot := v.foot.Get()
		if it.fill.Get() {
			foot = 0
		}
		return ui.Rect{Y: theme.BarHeight, W: size.Get().Width, H: max(size.Get().Height-theme.BarHeight-foot, 1)}
	}
	// from is the picture on the card, if it is in sight now.
	from := ui.NewSignal(ui.Rect{}).OwnedWrite()
	find := func() bool {
		if it.From == nil || it.picture.Peek() == nil || ui.Untrack(func() bool { return v.c.Preferences().ReduceMotion }) {
			return false
		}
		r, ok := it.From()
		at := room.Bounds()
		if !ok || r.Empty() || r.Intersect(at).Empty() {
			return false
		}
		from.Set(ui.Rect{X: r.X - at.X, Y: r.Y - at.Y, W: r.W, H: r.H})
		return true
	}

	grown, shown, cover := ui.NewAnimated(1, theme.Slide), ui.NewAnimated(1, theme.Fade), v.cover(it, it.leaving.Get, v.end)
	// The way in starts once the page was drawn where it starts: its first frame
	// takes long, and as much of a way that started before would be gone.
	var way *ui.Animated
	switch {
	case it.swift:
	case find():
		way = grown
	default:
		way = shown
	}
	if way != nil {
		way.Jump(0)
		ui.AfterFrame(func() {
			if way != nil && !it.leaving.Peek() {
				way.Set(1)
			}
			way = nil
		})
	}
	// It runs once it came in: starting it holds up the window a while, the first
	// time most, which would stop it on its way and have it jump to its end.
	ui.Watch(func() bool {
		return !it.leaving.Get() && grown.Settled() && shown.Settled() && grown.Get() == 1 && shown.Get() == 1
	}, func(in, _ bool) {
		if in && it.turn == 0 {
			v.start(it)
		}
	})
	// The picture on the card lies over the page on its way only: grown, the page
	// lies where it draws, laid out at another size than that picture. It fades
	// once the page is made, which holds up the window, so that its fading does
	// not stop on the way.
	card := ui.NewAnimated(0, theme.Fade)
	if way == grown {
		card.Jump(1)
	}
	ui.Watch(func() bool {
		return !it.leaving.Get() && grown.Settled() && grown.Get() == 1 && (it.web.Get() != nil || it.state.Get() == failed)
	}, func(in, _ bool) {
		if in {
			card.Set(0)
		}
	})
	ui.Watch(it.leaving.Get, func(leaving, was bool) {
		switch {
		case leaving && (grown.Peek() < 1 || find()): // on its way it goes back to where it came from
			grown.Set(0)
			card.Set(1)
		case leaving:
			shown.Set(0)
		case was:
			grown.Set(1)
			shown.Set(1)
		}
	})
	ui.Watch(func() bool { return it.leaving.Get() && grown.Settled() && shown.Settled() }, func(over, _ bool) {
		if over {
			v.c.Post(func() {
				if v.now.Peek() == it && it.leaving.Peek() {
					v.gone(it)
				}
			})
		}
	})

	at := func() ui.Rect { return between(from.Get(), whole(), grown.Get()) }
	v.heed(it)
	layer := ui.Box().Focusable().FocusRing(false).Role(ui.RoleGroup).Label(it.Name).IgnoreInput(it.leaving).
		Style(s.Position(s.Absolute), s.Insets(0), ui.LiveOpacity(shown)).
		OnKey(func(k ui.KeyEvent) bool {
			if k.Mods != ui.Cmd || k.Key != ui.KeySlash || !ui.Untrack(v.CanSource) {
				return false
			}
			v.ToggleSource()
			return true
		})
	it.back = func() { layer.Focus(ui.FocusOptions{PreventScroll: true, NoRing: true}) }
	layer.Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Insets(0), s.Background(theme.Canvas), ui.LiveOpacity(grown))
		pane := ui.Box().Style(s.Position(s.Absolute), s.Overflow(s.Clip), s.Background(theme.Canvas), s.Dynamic(func() s.Attr {
			r := at()
			return s.Of(s.Left(r.X), s.Top(r.Y), s.Width(r.W), s.Height(r.H), s.Radius(theme.RadiusCard*(1-reach(grown.Get()))))
		}))
		pane.Children(func() {
			v.screen(it, cover, func() ui.Size { return ui.Size{Width: whole().W, Height: whole().H} }, func() s.Transform {
				r, w := at(), whole()
				k := max(r.W/w.W, r.H/w.H)
				return s.Transform{X: (r.W - w.W*k) / 2, Scale: k, OriginX: s.Frac(0), OriginY: s.Frac(0)}
			}, card)
		})
		v.head(it).Style(ui.LiveOpacity(grown))
		if v.Talk.Foot != nil {
			ui.Show(func() bool { return !it.fill.Get() }, func() {
				kit.PageFoot(v.foot, func() { v.Talk.Foot(it.Local(), it.back) }).Style(ui.LiveOpacity(grown))
			})
		}
	})
	it.back()
}

// cover is how much the picture lies over the page: until that is drawn, and again
// as it goes away, for its process to end behind it.
func (v *Viewer) cover(it *visit, away func() bool, end func(*visit)) *ui.Animated {
	cover := ui.NewAnimated(1, theme.Fade)
	ui.Watch(func() bool { return it.state.Get() == coming || it.state.Get() == failed || away() }, func(on, _ bool) {
		if on {
			cover.Set(1)
		} else {
			cover.Set(0)
		}
	})
	ui.Watch(func() bool { return away() && cover.Settled() && cover.Get() == 1 }, func(hidden, _ bool) {
		if hidden {
			end(it)
		}
	})
	return cover
}

// screen is the page itself, as large as size says from the start and moved by
// pose, which may be nil, so that it never sees a size of the way. Over it are its
// picture and what it is written in.
//
// The picture is the shot of it laid out as large, where there is one. Where there
// is none, the card's stands in for it over the conversation as much as card says,
// while the page grows out of it (pose) and back, and nothing does in the gallery,
// where card is nil: the card's is of a window of its own, so it lies elsewhere
// than the page draws. With nothing over it, a spinner comes once the page kept one
// waiting a while.
func (v *Viewer) screen(it *visit, cover *ui.Animated, size func() ui.Size, pose func() s.Transform, card *ui.Animated) {
	it.room = size
	over := s.Of(s.Position(s.Absolute), s.Insets(0))
	late := ui.NewSignal(false)
	ui.OnCleanup(v.c.After(theme.SpinnerWait, func() { late.Set(true) }))
	type picture struct {
		*ui.Bitmap
		card bool // the card's
	}
	pictured := func() picture {
		if sh := it.shot.Get(); sh.fits(size()) {
			return picture{Bitmap: sh.picture}
		}
		if card != nil && it.picture.Get() != nil {
			return picture{Bitmap: it.picture.Get(), card: true}
		}
		return picture{}
	}
	ui.DynamicOn(it.web.Get, func(web ui.NativeWebView) {
		if web == nil {
			return
		}
		el := ui.WebView(web).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Dynamic(func() s.Attr {
			return s.Of(s.Width(size().Width), s.Height(size().Height))
		}))
		if pose != nil {
			el.Style(ui.LivePose(pose))
		}
	})
	still := ui.Box().PassThrough(true).AccessHidden(true).Style(over, s.Background(theme.Canvas), ui.LiveOpacity(cover))
	still.Children(func() {
		ui.DynamicOn(pictured, func(pic picture) {
			if pic.card {
				ui.Image(pic.Bitmap).Fit(ui.Cover).ObjectPosition(0.5, 0).AccessHidden(true).Style(over, ui.LiveOpacity(card))
			} else if pic.Bitmap != nil {
				ui.Image(pic.Bitmap).Fit(ui.Cover).ObjectPosition(0.5, 0).AccessHidden(true).Style(s.Width(s.Fill), s.Height(s.Fill))
				return
			}
			middle := s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center))
			ui.Show(func() bool { return it.state.Get() == failed }, func() {
				ui.Column().Style(middle).Children(func() {
					kit.Icon(kit.SymBrowser, theme.IconHero, theme.Tertiary)
				})
			})
			ui.Show(func() bool { return it.state.Get() == coming && late.Get() && (!pic.card || card.Get() == 0) }, func() {
				ui.Column().Style(middle).Role(ui.RoleStatus).Label(locales.GalleryLoading()).Children(func() { kit.Busy(theme.Spinner) })
			})
		})
	})
	ui.DynamicOn(it.written, func(text gallery.Page) {
		if text != nil {
			ui.Box().Style(over, s.Background(theme.Leaf)).Children(func() { text.View(gallery.Here{Back: func() { it.back() }}.Talks(v.Talk, it.Local())) })
		}
	})
}

// between is the way from the picture to the whole. A spring that is turned round
// may reach a little past either.
func between(a, b ui.Rect, t float32) ui.Rect {
	t = reach(t)
	mix := func(x, y float32) float32 { return x + (y-x)*t }
	return ui.Rect{X: mix(a.X, b.X), Y: mix(a.Y, b.Y), W: mix(a.W, b.W), H: mix(a.H, b.H)}
}

func reach(t float32) float32 { return min(max(t, 0), 1) }

// head is the top of the page, all of the toolbar's row: back, the name,
// what the page is about just now, and what else can be done, a button each.
func (v *Viewer) head(it *visit) ui.Element {
	return kit.PageHead(kit.PageTop{Lead: v.Lead, File: true, Name: func() string { return it.Name }, Back: func() { v.Leave() },
		Says: func() {
			v.says(it)
			if v.Talk.Sign != nil {
				v.Talk.Sign()
			}
		},
		Tools: func() {
			v.tools(it)
			kit.FillTool(it.fill.Get, v.ToggleFill)
		}})
}

func (v *Viewer) says(it *visit) {
	v.speaks(it)
	ui.Show(func() bool { return it.sounds.Get() && it.state.Get() != failed }, func() { v.speaker(it) })
}

// tools are the buttons of a page, wherever it runs.
func (v *Viewer) tools(it *visit) {
	kit.ToolButton(kit.SymRetry, locales.FilesReload(), func() { v.reload(it) })
	if v.Peek.Browse != nil {
		kit.ToolButton(kit.SymBrowse, locales.FilesBrowse(), func() { v.browse(it.Local()) })
	}
	if v.Peek.Reveal != nil {
		kit.ToolButton(kit.SymFolder, locales.FilesReveal(), func() { kit.Tell(locales.CommonNotOpened(), v.Peek.Reveal(it.Local())) })
	}
	ui.Show(func() bool { return it.text.Get() != nil }, func() {
		label := func() string {
			if it.source.Get() {
				return locales.FilesShowPage()
			}
			return locales.FilesSource()
		}
		b := kit.FlipTool(it.source.Get, kit.Face{Symbol: kit.SymCode, Label: locales.FilesSource}, kit.Face{Symbol: kit.SymBrowser, Label: locales.FilesShowPage}, func() { v.turn(it) })
		kit.Hinted(b, label, ui.Cmd, ui.KeySlash)
	})
}

// speaks is one line about the page and the one thing to do about it. What is
// wrong stays, where a link would have led goes by itself.
func (v *Viewer) speaks(it *visit) {
	ui.Watch(it.leads.Get, func(to, _ string) {
		if to != "" {
			ui.OnCleanup(v.c.After(told, func() { it.leads.Set("") }))
		}
	})
	ui.DynamicOn(it.notice, func(words string) {
		if words == "" {
			return
		}
		to, wrong := it.leads.Peek(), it.state.Peek() == failed || it.state.Peek() == stuck
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.MinWidth(0), kit.Arrive).Children(func() {
			ui.Text(words).Style(theme.Note, theme.OneLine, s.MinWidth(0)).Role(ui.RoleStatus)
			if wrong {
				kit.Button(locales.FilesReload, kit.Quiet, func() { v.reload(it) })
				return
			}
			kit.Button(locales.FilesBrowse, kit.Quiet, func() {
				it.leads.Set("")
				v.browse(to)
			})
		})
	})
}

func (v *Viewer) speaker(it *visit) {
	ui.DynamicOn(it.muted.Get, func(muted bool) {
		icon, label := kit.SymSound, locales.FilesMute()
		if muted {
			icon, label = kit.SymMuted, locales.FilesSound()
		}
		kit.ToolButton(icon, label, func() {
			it.muted.Set(!muted)
			if it.run != nil {
				it.run.Mute(!muted)
			}
		})
	})
}

// Opens takes over the web pages of peek.
func (v *Viewer) Opens() {
	v.Peek.Run = func(o files.Opening) { v.Open(o) }
	if v.Looks != nil {
		v.Peek.Page = v.Looks.Look
	}
}
