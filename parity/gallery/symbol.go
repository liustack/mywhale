package main

import (
	"github.com/egoist/mygo/plugins/sfsymbols"

	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/parity/scene"
	"github.com/liustack/mywhale/theme"
)

// symbol draws c's symbol as mywhale's icons draw, or, as proposed, as large
// as AppKit draws it at the same font size.
func (b *board) symbol(c scene.Cell) {
	w := map[int]sfsymbols.Weight{400: sfsymbols.Regular, 500: sfsymbols.Medium, 600: sfsymbols.Semibold}[c.Weight]
	if b.proposed {
		sfsymbols.Symbol(c.Symbol).Points(c.Size).Weight(w).Color(theme.Text).AccessHidden(true)
		return
	}
	kit.Icon(c.Symbol, theme.Icon{Size: c.Size, Weight: w}, theme.Text)
}
