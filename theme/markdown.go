package theme

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/syntax"
)

// Markdown 是鲸鱼的话的排法。代码只用三种颜色，不抢正文。
func Markdown() *markdown.Theme {
	code := &markdown.CodeColors{Text: Text}
	paint := func(c s.Color, kinds ...syntax.TokenKind) {
		for _, k := range kinds {
			code.Tokens[k].Color = c
		}
	}
	paint(pair("#1f6a8c", "#7cc4e0"), syntax.TokenKeyword)
	paint(Moss, syntax.TokenString)
	paint(pair("#9a5b13", "#e0b074"), syntax.TokenNumber)
	paint(Tertiary, syntax.TokenComment)
	return &markdown.Theme{
		FontSize: SizeBody, LineHeight: BodyLeading, CodeLineHeight: 1.36,
		Text: Text, Muted: Secondary, Link: Accent, Strong: Text, StrongWeight: s.Semibold,
		Code: Text, CodeBackground: Sheet, CodeSize: 0.88, InlineCodeSize: 0.9, InlineCodePadding: 0.28,
		BlockSpacing: 0.72, ItemSpacing: 0.3, ListIndent: 1.5,
		Headings: [6]markdown.HeadingStyle{
			{Size: 1.36, Weight: s.Semibold, Top: 1.3, Bottom: 0.5}, {Size: 1.2, Weight: s.Semibold, Top: 1.2, Bottom: 0.45},
			{Size: 1.07, Weight: s.Semibold, Top: 1, Bottom: 0.4}, {Size: 1, Weight: s.Semibold, Top: 0.9, Bottom: 0.35},
			{Size: 1, Weight: s.Semibold, Top: 0.9, Bottom: 0.35}, {Size: 1, Weight: s.Medium, Top: 0.9, Bottom: 0.35},
		},
		QuoteBar: Line, QuoteText: Secondary, QuoteBarWidth: 2, Rule: Line,
		CodeBlockBackground: Sheet, CodeBlockBorder: s.Transparent, CodeBlockRadius: RadiusCard, CodeBlockPadding: 1, CodeColors: code,
		TableBorder: Line, TableHeader: Sheet, TableCellPadding: [2]float32{0.8, 0.45}, Checkbox: Accent,
	}
}
