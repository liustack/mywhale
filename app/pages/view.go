package pages

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// View draws the page that is open over the whole of the box around it, whose top
// lies under the toolbar.
func (v *Viewer) View() {
	v.c = ui.Current()
	ui.OnCleanup(v.Drop)
	// The box is always there, so that how large it is is known as a page opens.
	room := ui.Box().PassThrough(func() bool { return v.now.Get() == nil }).Style(s.Position(s.Absolute), s.Insets(0), s.Overflow(s.Clip))
	room.Children(func() {
		ui.DynamicOn(v.now.Get, func(it *visit) {
			if it != nil {
				v.draw(it, room)
			}
		})
	})
}

// draw is one page: the paper that hides the conversation, the page itself on its
// way from its picture to the whole of the room, and the bar.
func (v *Viewer) draw(it *visit, room ui.Element) {
	size := room.Size()
	whole := func() ui.Rect {
		top := theme.BarHeight + bar()
		return ui.Rect{Y: top, W: size.Get().Width, H: max(size.Get().Height-top, 1)}
	}
	// from is the picture on the card, if it is in sight now.
	from := ui.NewSignal(ui.Rect{}).OwnedWrite()
	find := func() bool {
		if it.From == nil || it.Picture == nil || ui.Untrack(func() bool { return v.c.Preferences().ReduceMotion }) {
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

	grown, shown, cover := ui.NewAnimated(1, theme.Slide), ui.NewAnimated(1, theme.Fade), ui.NewAnimated(1, theme.Fade)
	switch {
	case it.swift:
	case find():
		grown.Jump(0)
		grown.Set(1)
	default:
		shown.Jump(0)
		shown.Set(1)
	}
	ui.Watch(it.leaving.Get, func(leaving, was bool) {
		switch {
		case leaving && (grown.Peek() < 1 || find()): // on its way it goes back to where it came from
			grown.Set(0)
		case leaving:
			shown.Set(0)
		case was:
			grown.Set(1)
			shown.Set(1)
		}
	})
	// The picture lies over the page until that is drawn, and again as it leaves:
	// the process of the page ends behind it.
	ui.Watch(func() bool { return it.state.Get() == coming || it.state.Get() == failed || it.leaving.Get() }, func(on, _ bool) {
		if on {
			cover.Set(1)
		} else {
			cover.Set(0)
		}
	})
	ui.Watch(func() bool { return it.leaving.Get() && cover.Settled() && cover.Get() == 1 }, func(hidden, _ bool) {
		if hidden {
			v.end(it)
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
	layer := ui.Box().Focusable().FocusRing(false).Role(ui.RoleGroup).Label(it.Name).IgnoreInput(it.leaving).
		Style(s.Position(s.Absolute), s.Insets(0), ui.LiveOpacity(shown))
	layer.Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Insets(0), s.Background(theme.Canvas), ui.LiveOpacity(grown))
		pane := ui.Box().Style(s.Position(s.Absolute), s.Overflow(s.Clip), s.Background(theme.Canvas), s.Dynamic(func() s.Attr {
			r := at()
			return s.Of(s.Left(r.X), s.Top(r.Y), s.Width(r.W), s.Height(r.H), s.Radius(theme.RadiusCard*(1-reach(grown.Get()))))
		}))
		pane.Children(func() {
			ui.DynamicOn(it.web.Get, func(web ui.NativeWebView) {
				if web == nil {
					return
				}
				// It is laid out as large as it will be from the start, and shown
				// smaller on the way, so that it never sees a size of the way.
				ui.WebView(web).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Dynamic(func() s.Attr {
					w := whole()
					return s.Of(s.Width(w.W), s.Height(w.H))
				}), ui.LivePose(func() s.Transform {
					r, w := at(), whole()
					k := max(r.W/w.W, r.H/w.H)
					return s.Transform{X: (r.W - w.W*k) / 2, Scale: k, OriginX: s.Frac(0), OriginY: s.Frac(0)}
				}))
			})
			still := ui.Box().PassThrough(true).AccessHidden(true).Style(s.Position(s.Absolute), s.Insets(0), s.Background(theme.Canvas), ui.LiveOpacity(cover))
			still.Children(func() {
				if it.Picture != nil {
					ui.Image(it.Picture).Fit(ui.Cover).ObjectPosition(0.5, 0).AccessHidden(true).Style(s.Width(s.Fill), s.Height(s.Fill))
					return
				}
				ui.Show(func() bool { return it.state.Get() == failed }, func() {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						kit.Icon("globe", theme.IconHero, theme.Tertiary)
					})
				})
			})
		})
		v.strip(it).Style(ui.LiveOpacity(grown))
	})
	layer.Focus(ui.FocusOptions{PreventScroll: true, NoRing: true})
}

// between is the way from the picture to the whole. A spring that is turned round
// may reach a little past either.
func between(a, b ui.Rect, t float32) ui.Rect {
	t = reach(t)
	mix := func(x, y float32) float32 { return x + (y-x)*t }
	return ui.Rect{X: mix(a.X, b.X), Y: mix(a.Y, b.Y), W: mix(a.W, b.W), H: mix(a.H, b.H)}
}

func reach(t float32) float32 { return min(max(t, 0), 1) }

// strip is the bar: back, the name, what the page is about just now, and what else
// can be done.
func (v *Viewer) strip(it *visit) ui.Element {
	back := locales.CommonBack()
	row := ui.Row().Role(ui.RoleToolbar).Label(it.Name).Style(s.Position(s.Absolute), s.Top(theme.BarHeight), s.Left(0), s.Right(0), s.Height(bar),
		s.Padding(0, theme.SM), s.Gap(theme.SM), s.Align(s.Center), s.BorderWidth(0, 0, theme.Line, 0), s.BorderColor(theme.Separator), kit.Recede())
	return row.Children(func() {
		kit.IconButton("chevron.left", back, func() { v.Leave() }).Tooltip(back + " " + ui.ShortcutText(0, ui.KeyEscape))
		ui.Text(it.Name).Style(theme.Headline, theme.OneLine, s.Grow(1), s.MinWidth(0)).TruncateMiddle().Role(ui.RoleHeading)
		v.speaks(it)
		ui.Show(func() bool { return it.sounds.Get() && it.state.Get() != failed }, func() { v.speaker(it) })
		kit.IconMenu("ellipsis", locales.CommonMore(), func(m *ui.Menu) {
			if v.Peek.Browse != nil {
				m.Item(locales.FilesBrowse()).Icon(kit.MenuIcon("safari")).OnClick(func() { v.browse(it.Local()) })
			}
			if v.Peek.Reveal != nil {
				m.Item(locales.FilesReveal()).Icon(kit.MenuIcon("folder")).OnClick(func() { kit.Tell(locales.CommonNotOpened(), v.Peek.Reveal(it.Local())) })
			}
			m.Separator()
			m.Item(locales.FilesReload()).Icon(kit.MenuIcon("arrow.clockwise")).OnClick(func() { v.reload(it) })
		})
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
		icon, label := "speaker.wave.2", locales.FilesMute()
		if muted {
			icon, label = "speaker.slash", locales.FilesSound()
		}
		kit.IconButton(icon, label, func() {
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
