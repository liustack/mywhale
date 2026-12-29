package whales

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Peeks 是点别的鲸鱼的头像和名字弹出来的概览，照「邮件」里点发件人的样子：一张浮着的小卡，
// 箭头指着点的那个头像，只看不改，「打开」才去它那里。一扇窗口一份，同一时间只开一张，
// 点另一头的头像直接换过去。指针停着只出系统样子的帮助标签：名字和它此刻的那一行。
type Peeks struct {
	Roster *Roster
	// Here 是这扇窗口眼前的那头鲸鱼，它的头像不弹。
	Here func() int64
	// Threads 是一头鲸鱼在跑的支线叫什么，最多 theme.PeekThreads 条。
	Threads func(whale int64) []string
	// Open 去它的对话，Need 去「需要你的」里它等得最久的那件。
	Open, Need func(whale int64)

	open *ui.Signal[bool] // 开着的那一张，没有就是 nil
}

// Face 画别的鲸鱼的头像和名字，照「邮件」里发件人的名字画成一小块（token）：指针移上去只有它自己变亮，
// 名字后面出一个朝下的小箭头，点它、聚焦时按空格、右键挑「看一眼」，弹出它的概览。指针还是箭头。
// 眼前就是这头的、它删了的、没有 Peeks 的，只画不点。look 和 name 是那一行当时写的，鲸鱼删了也画得出。
// peek 弹出这一块的概览，给它所在那一行的右键菜单用。这一块此刻点不了时什么都不做。
func (p *Peeks) Face(id int64, look Look, name string, size float32, words s.Attr) (peek func()) {
	plain := func() {
		ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center), s.MinWidth(0)).Children(func() { p.face(look, name, size, words) })
	}
	if p == nil {
		plain()
		return func() {}
	}
	open := ui.NewSignal(false)
	can := func() bool { return id != p.Here() && p.Roster.Find(id).ID != 0 }
	ui.Show(can, func() { p.button(id, look, name, size, words, open) }, plain)
	return func() {
		if ui.Untrack(can) && !open.Peek() {
			p.toggle(open)
		}
	}
}

// Menu 是写着这头鲸鱼的那一行的右键菜单：只有「看一眼」，和菜单只写动作的规矩一样，不写是哪一头。
func (p *Peeks) Menu(peek func()) func(m *ui.Menu) {
	return func(m *ui.Menu) { m.Item(locales.PeekMenu()).OnClick(peek) }
}

// toggle 开或关一张概览。一次只开一张，开另一张时先关上开着的那张。
func (p *Peeks) toggle(open *ui.Signal[bool]) {
	if open.Peek() {
		open.Set(false)
		return
	}
	if was := p.open; was != nil && was != open {
		was.Set(false)
	}
	p.open = open
	open.Set(true)
}

func (p *Peeks) face(look Look, name string, size float32, words s.Attr) {
	Still(look, name, func() State { return Idle }, size)
	ui.Text(name).Style(words, theme.OneLine, s.MinWidth(0))
}

func (p *Peeks) button(id int64, look Look, name string, size float32, words s.Attr, open *ui.Signal[bool]) {
	k := func() Whale { return p.Roster.Find(id) }
	b := ui.ButtonBase().Label(kit.Named(locales.PeekLabel, name)).Expanded(open).
		Tooltip(func() string { return kit.Say(k().Name, p.Roster.Under(k())) }).
		OnClick(func() { p.toggle(open) }).
		Style(s.Gap(theme.XS), s.Align(s.Center), s.MinWidth(0), s.Shrink(1), s.Padding(theme.TokenPadY, theme.TokenPadX), s.Margin(-theme.TokenPadY, -theme.TokenPadX),
			s.Radius(theme.TokenRadius), s.Hover(s.Background(theme.Token)), s.When(open, s.Background(theme.Token)), s.Pressed(s.Background(theme.TokenHeld)))
	b.Group().ContextMenu(p.Menu(func() {
		if !open.Peek() {
			p.toggle(open)
		}
	}))
	b.Children(func() {
		p.face(look, name, size, words)
		ui.Box().Style(s.Width(theme.TokenChevron), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(func() {
			kit.Icon(kit.SymToken, theme.IconTick, theme.Secondary).Style(s.Opacity(0), s.GroupHover(s.Opacity(1)), s.When(open, s.Opacity(1)))
		})
	})
	ui.PopoverBase(b, open, func(panel ui.Element) { p.card(id, b, panel, func() { open.Set(false) }) }, ui.Placement{Side: ui.SideBottom, Offset: theme.XS})
}

// card 是概览那一张：头像、名字、目标，它此刻的那一行，等你的几件，在跑的支线，最后一句话，「打开」。
// 多大只看装了什么。箭头在朝着头像的那一边，指着头像的正中。
func (p *Peeks) card(id int64, anchor, panel ui.Element, shut func()) {
	k := ui.NewMemo(func() Whale { return p.Roster.Find(id) })
	side := ui.NewMemo(func() ui.Side { return panel.AttachedPlacement().Side })
	panel.Style(s.Width(theme.PeekWidth), s.Padding(theme.PeekArrowUp, 0)).Label(func() string { return k.Get().Name })
	body := kit.Raise(ui.Column(), theme.Float).Style(s.Width(s.Fill), s.Padding(theme.MD), s.Gap(theme.SM))
	body.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(func() Look { return k.Get().Look }, func(l Look) {
				Still(l, func() string { return k.Get().Name }, func() State { return k.Get().State }, theme.FaceRow)
			})
			kit.Two(func() {
				ui.Text(func() string { return k.Get().Name }).Style(theme.Headline, theme.OneLine)
			}, func() {
				ui.Show(func() bool { return k.Get().Duty != "" }, func() {
					ui.Text(func() string { return k.Get().Duty }).Style(theme.Note, s.MaxLines(2))
				})
			})
		})
		now := func() string { return p.Roster.Under(k.Get()) }
		ui.Show(func() bool { return now() != "" && now() != k.Get().Last }, func() {
			ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center)).Role(ui.RoleStatus).Children(func() {
				ui.Show(func() bool { return k.Get().State.Busy() }, func() { kit.Busy(theme.SpinSmall) })
				ui.Text(now).Style(theme.Body, s.TextColor(theme.Secondary), s.MaxLines(2), s.MinWidth(0))
			})
		})
		ui.Show(func() bool { return k.Get().Waiting > 0 && p.Need != nil }, func() {
			waits := func() string { return locales.WhaleWaiting(k.Get().Waiting) }
			ui.ButtonBase().Label(waits).OnClick(func() { shut(); p.Need(id) }).
				Style(s.Gap(theme.XS), s.Align(s.Center), s.AlignSelf(s.Start), s.Pressed(s.Opacity(theme.Dimmed))).Children(func() {
				ui.Text(waits).Style(theme.Body, s.TextColor(theme.Link))
				kit.Arrow()
			})
		})
		threads := ui.NewMemoFunc(func() []string {
			if p.Threads == nil {
				return nil
			}
			all := p.Threads(id)
			return all[:min(len(all), theme.PeekThreads)]
		}, slices.Equal)
		ui.Show(func() bool { return len(threads.Get()) > 0 }, func() {
			ui.Column().Style(s.Gap(theme.XS)).Children(func() {
				ui.Text(locales.PeekThreads).Style(theme.Section)
				ui.DynamicOnFunc(threads.Get, func(all []string) {
					for _, title := range all {
						ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center)).Children(func() {
							kit.Icon(kit.Task, theme.IconNote, theme.Secondary)
							ui.Text(title).Style(theme.Body, theme.OneLine, s.MinWidth(0))
						})
					}
				}, slices.Equal)
			})
		})
		ui.Show(func() bool { return k.Get().Last != "" }, func() {
			kit.Two(func() {
				ui.Text(func() string { return k.Get().Last }).Style(theme.Body, s.MaxLines(2))
			}, func() {
				ui.Text(func() string { return kit.When(k.Get().LastAt, p.Roster.Now()) }).Style(theme.Note, theme.Figures)
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.PaddingTop(theme.XS)).Children(func() {
			kit.Button(locales.PeekOpen(), kit.Prominent, func() { shut(); p.Open(id) })
		})
		tip(anchor, body, side.Get)
	})
}

// tip 是概览指着头像的那个箭头，画在朝着它的那条边外面，压住那一段细边。
func tip(anchor, body ui.Element, side func() ui.Side) {
	ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Width(theme.PeekArrow), s.Height(theme.PeekArrowUp+theme.Hairline),
		s.Dynamic(func() s.Attr {
			a, b := anchor.Bounds(), body.Bounds()
			x := min(max(a.X+a.W/2-b.X-theme.PeekArrow/2, theme.RadiusPanel), max(b.W-theme.RadiusPanel-theme.PeekArrow, theme.RadiusPanel))
			if side() == ui.SideTop { // 概览在头像上面，箭头朝下
				return s.Of(s.Left(x), s.Bottom(-theme.PeekArrowUp))
			}
			return s.Of(s.Left(x), s.Top(-theme.PeekArrowUp))
		})).Draw(func(g *ui.Painter, r ui.Rect) {
		down := ui.Untrack(side) == ui.SideTop
		tipY, baseY := r.Y, r.Y+r.H
		if down {
			tipY, baseY = r.Y+r.H, r.Y
		}
		edge := (&ui.Path{}).MoveTo(r.X, baseY).LineTo(r.X+r.W/2, tipY).LineTo(r.X+r.W, baseY)
		g.FillPath((&ui.Path{}).MoveTo(r.X, baseY).LineTo(r.X+r.W/2, tipY).LineTo(r.X+r.W, baseY).Close(), theme.Raised)
		g.StrokePath(edge, theme.Hairline, theme.Separator)
	})
}
