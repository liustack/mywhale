package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liustack/mywhale/theme"
)

// propose changes the window's theme to what the measurements ask for, to
// measure that it helps before mywhale's own theme changes.
func (b *board) propose() {
	c := ui.Current()
	light := *ui.Untrack(c.Theme)
	light.Caret, light.SelectionFillsLines = ui.MacCaret(), true
	dark := light
	c.SetThemes(&light, &dark)
}

// ring gives a field the system's focus ring: 3 points of the accent, half
// through, around a field that turns white.
func ring(field ui.Element) {
	field.Style(s.Background(theme.Canvas), s.BorderWidth(0.5), s.BorderColor(s.Palette.Border),
		ui.Animate(&ui.Transition{Animation: theme.Quick, Colors: true, Shadow: true}),
		s.Shadow(s.BoxShadow{Spread: 0, Color: theme.Accent.Alpha(0)}),
		s.Focused(s.Shadow(s.BoxShadow{Spread: 3, Color: theme.Accent.Alpha(0.46)})))
}
