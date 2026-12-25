package main

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liustack/mywhale/theme"
)

// propose changes the window's theme to what the measurements ask for, to
// measure that it helps before mywhale's own theme changes. Mywhale's theme
// sets itself anew as the window comes to the front or goes to the back.
func (b *board) propose() {
	c := ui.Current()
	active := c.WindowActive()
	ui.Effect(func() {
		c.Preferences()
		active.Get()
		look := *ui.Untrack(c.Theme)
		look.Caret, look.SelectionFillsLines = ui.MacCaret(), true
		look.TooltipDelay, look.TooltipWarm = 1500*time.Millisecond, 500*time.Millisecond
		look.ScrollbarStyle, look.DisabledText = ui.MacScrollbar(look.Dark), s.RGBA(0, 0, 0, 0.5)
		if look.Dark {
			look.DisabledText = s.RGBA(255, 255, 255, 0.5)
		}
		c.SetThemes(&look, &look)
	})
	ground, words, line := s.Hex("#e6e6e6"), s.Hex("#4d4d4d"), s.RGBA(0, 0, 0, 0.15)
	if ui.Untrack(c.Theme).Dark {
		ground, words, line = s.Hex("#4d4f4f"), s.Hex("#efefef"), s.RGBA(255, 255, 255, 0.15)
	}
	c.SetTooltipStyle(s.Of(s.FontSize(11), s.LineHeight(1.4), s.Padding(2.5, 6), s.Radius(6), s.Background(ground), s.TextColor(words),
		s.BorderWidth(0.5), s.BorderColor(line), s.Shadow(s.BoxShadow{Y: 2, Blur: 6, Color: s.RGBA(0, 0, 0, 0.2)})))
}

// below places the tip of el as the system does: under the pointer, its left
// edge at it.
func below(el ui.Element) {
	el.TooltipPlacement(ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 18}).TooltipAtPointer()
}

// ring gives a field the system's focus ring: 3 points of the accent, half
// through, around a field that turns white.
func ring(field ui.Element) {
	field.Style(s.Background(theme.Canvas), s.BorderWidth(0.5), s.BorderColor(s.Palette.Border),
		ui.Animate(&ui.Transition{Animation: theme.Quick, Colors: true, Shadow: true}),
		s.Shadow(s.BoxShadow{Spread: 0, Color: theme.Accent.Alpha(0)}),
		s.Focused(s.Shadow(s.BoxShadow{Spread: 3, Color: theme.Accent.Alpha(0.46)})))
}
