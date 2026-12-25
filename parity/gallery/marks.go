package main

import (
	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/parity/scene"
	"github.com/liustack/mywhale/theme"
)

// inks are mywhale's colors for the system's.
var inks = map[string]s.Color{"red": theme.Bad, "orange": theme.Waiting, "green": theme.Good, "blue": theme.Unseen, "gray": theme.Secondary, "label": theme.Label}

// tiles are the grounds of the tiles. Red and green are no tile's in mywhale,
// and stand here to compare the drawing.
var tiles = map[string]s.Color{"gray": theme.TileGray, "blue": theme.TileBlue, "indigo": theme.TileIndigo, "cyan": theme.TileCyan,
	"red": s.Hex("#ff383c"), "green": s.Hex("#34c759")}

// grades are the icons' sizes, by where they stand.
var grades = map[string]theme.Icon{"row": theme.IconBar, "head": theme.IconHead, "push": theme.IconPush, "chevron": theme.IconTick, "hero": theme.IconHero}

// mark draws a cell of the scene of marks.
func mark(c scene.Cell) {
	switch c.Kind {
	case "dot":
		tone := map[string]kit.Tone{"orange": kit.Asks, "blue": kit.News, "red": kit.Alarm, "green": kit.Checked}[c.Ink]
		kit.Dot(c.ID, func() kit.Tone { return tone }, func() bool { return false })
	case "spin":
		kit.Busy(c.Size)
	case "tile":
		kit.Tile(c.Symbol, tiles[c.Ink])
	case "grade":
		ink := theme.Label
		if c.State == "chevron" || c.State == "hero" {
			ink = theme.Tertiary
		}
		kit.Icon(c.Symbol, grades[c.State], ink)
	case "sign", "layers":
		if c.State == "palette" {
			kit.Icon(c.Symbol, theme.Icon{Size: c.Size}, inks[c.Ink])
			return
		}
		sym := sfsymbols.Symbol(c.Symbol).Points(c.Size).Color(inks[c.Ink])
		switch c.State {
		case "multicolor":
			sym.Multicolor()
		case "hierarchical":
			sym.Hierarchical()
		}
	case "side":
		chosen := c.State == "chosen"
		ground := s.Transparent
		if chosen {
			ground = theme.Chosen
		}
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Margin(0, theme.SM), s.Padding(0, theme.SM, 0, theme.SM+2), s.Gap(theme.SM), s.Align(s.Center), s.Radius(theme.RadiusRow), s.Background(ground)).Children(func() {
			kit.SideIcon(c.Symbol, func() bool { return chosen })
			text := ui.Text("收件箱").Style(s.FontSize(theme.SizeBody), s.Grow(1))
			if chosen {
				text.Style(s.TextColor(theme.OnAccent), s.FontWeight(s.Semibold))
			}
			if c.Text != "" {
				kit.Tally(c.Text, func() bool { return chosen })
			}
		})
	}
}
