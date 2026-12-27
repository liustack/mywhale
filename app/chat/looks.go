package chat

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// How files look in the conversation. A picture is just the picture. A page, a
// slide or a film is a card with what is in it above its name. Everything else
// is its icon and its name, and so is a file the system has no picture of.

// attached is what came with your words, all of it to the right: the pictures,
// then the cards, then the files by name.
func (v *Stage) attached(t *Thread, as []Attachment) {
	var pics, cards, rest []Attachment
	for _, a := range as {
		switch f := a.look(); {
		case a.Folder || !v.Peek.CanLook(f):
			rest = append(rest, a)
		case files.Pictorial(f.Path):
			pics = append(pics, a)
		default:
			cards = append(cards, a)
		}
	}
	alone := len(pics)+len(cards) == 1
	all := func() []files.File { return v.around(t) }
	row := func(of []Attachment, one func(p *files.Spot, a Attachment)) {
		if len(of) == 0 {
			return
		}
		ui.Row().Style(s.Gap(theme.SM), s.Wrap(true), s.Justify(s.End), s.MaxWidth(s.Percent(theme.BubbleShare))).Children(func() {
			for _, a := range of {
				one(v.Peek.Spot(a.look()), a)
			}
		})
	}
	row(pics, func(p *files.Spot, a Attachment) {
		w, h := theme.LookRow*theme.LookWide, theme.LookRow
		if alone {
			w, h = theme.Look, theme.Look
		}
		f := p.Frame(w, h)
		ui.Show(f.Shows, func() { bare(p, f, theme.RadiusCard, all) }, func() { fileChip(p, a, all) })
	})
	row(cards, func(p *files.Spot, a Attachment) {
		tile(p, alone, func() string { return kit.Bytes(a.Size) }, all)
	})
	row(rest, func(p *files.Spot, a Attachment) { fileChip(p, a, all) })
}

// bare is a picture with nothing around it. Pressing it looks at it.
func bare(p *files.Spot, f *files.Frame, radius float32, all func() []files.File) {
	p.Handle(ui.ButtonBase(), all).Style(s.Radius(radius), s.MaxWidth(s.Fill), s.Pressed(s.Opacity(theme.Dimmed))).
		Children(func() { f.Paint(s.Radius(radius)) })
}

// handed is what a whale hands over at once. The files there is something to
// see of are cards side by side, the others are lines of one card. What is not
// there any more is faded and says so, and so does what was changed since.
func (v *Stage) handed(t *Thread, fs []artifacts.File) {
	var seen, rest []artifacts.File
	for _, f := range fs {
		if v.Peek.CanLook(f.Look(nil)) {
			seen = append(seen, f)
		} else {
			rest = append(rest, f)
		}
	}
	all := func() []files.File { return v.around(t) }
	under := func(p *files.Spot, f artifacts.File) func() string {
		return func() string {
			if f.Changed(p.Now()) {
				return locales.FilesChanged()
			}
			return kit.Bytes(f.Size)
		}
	}
	if len(seen) > 0 {
		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Wrap(true)).Children(func() {
			for _, f := range seen {
				p := v.Peek.Spot(f.Look(nil))
				tile(p, len(seen) == 1, under(p, f), all)
			}
		})
	}
	if len(rest) > 0 {
		kit.Card(func() {
			for i, f := range rest {
				if i > 0 {
					kit.Rule(theme.Lead)
				}
				p := v.Peek.Spot(f.Look(nil))
				plainly(p, under(p, f), all)
			}
		})
	}
}

// tile is a card of one file: what is in it, and under that its name. The room
// for the picture is there before the picture is. alone is a large one.
func tile(p *files.Spot, alone bool, under func() string, all func() []files.File) {
	wide, w, h := theme.TileWidth, theme.TileWidth-2*theme.SM, theme.TileHigh-2*theme.SM
	edge := false
	if alone {
		// A picture as wide as the card reaches its edges. A narrower one, as a
		// page is, lies on the card with room around it.
		wide, w, h = theme.Look, theme.Look, theme.Look
		if as, _ := p.Room(w, h); as >= wide {
			edge = true
		} else {
			h -= 2 * theme.MD
		}
	}
	f := p.Frame(w, h)
	ui.Show(f.Shows, func() {
		p.Handle(kit.Tile(func() {
			area := ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center))
			switch {
			case edge:
			case alone:
				area.Style(s.Padding(theme.MD, theme.MD, 0, theme.MD))
			default: // all of one size, whatever is in them, so that the names line up
				area.Style(s.Height(theme.TileHigh), s.Padding(theme.SM))
			}
			area.Children(func() {
				if edge {
					f.Paint(s.Radius(theme.RadiusCard, theme.RadiusCard, 0, 0))
				} else {
					f.Paint(s.Radius(theme.RadiusSmall))
				}
			})
			kit.Entry(theme.RowTall, func() { p.Icon(FileIcon(p.Name)) }, func() { said(p, under) })
		}), all).Style(s.Width(wide), s.MaxWidth(s.Fill)).Description(state(p, under))
	}, func() {
		kit.Card(func() { plainly(p, under, all) }).Style(s.Width(wide), s.MaxWidth(s.Fill))
	})
}

// plainly is a file by its icon and its name, a line of a card.
func plainly(p *files.Spot, under func() string, all func() []files.File) {
	p.Handle(kit.EntryButton(theme.RowTall, "", nil, func() { p.Icon(FileIcon(p.Name)) }, func() { said(p, under) }), all).Description(state(p, under))
}

// said is the name, and under it how large the file is or what became of it.
func said(p *files.Spot, under func() string) {
	kit.Two(func() { p.Title() }, func() { ui.Text(state(p, under)).Style(theme.Note, theme.Figures, theme.OneLine) })
}

func state(p *files.Spot, under func() string) func() string {
	return func() string {
		if p.Missing() {
			return locales.CommonGone()
		}
		return under()
	}
}
