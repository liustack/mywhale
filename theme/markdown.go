package theme

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/syntax"
)

// tokens 是代码的颜色，只给四类字上色，其余都是正文色。
var tokens = map[syntax.TokenKind]s.Color{
	syntax.TokenKeyword: pair("#1f6a8c", "#7cc4e0"),
	syntax.TokenString:  Moss,
	syntax.TokenNumber:  pair("#9a5b13", "#e0b074"),
	syntax.TokenComment: Tertiary,
}

// Diff 是差异视图的颜色：增是苔绿，减是红，和数字的颜色同一套。
func Diff() *editor.Theme {
	t := &editor.Theme{Background: Canvas, Text: Text, LineNumber: Tertiary, Added: Moss, Deleted: Coral, Modified: Secondary,
		MatchingBracket: s.RGBA(0, 0, 0, 0.004)} // 只读的，不用框出光标旁的括号。全透明会被当成没写
	for k := range t.Tokens {
		t.Tokens[k].Color = Text
	}
	t.Tokens[syntax.TokenComment].Color = Tertiary // 别的不上色，红绿只留给增和减
	return t
}

// Markdown 是鲸鱼的话的排法。字号不写，跟着窗口的正文字号走。代码只用三种颜色，不抢正文。
func Markdown() *markdown.Theme {
	code := &markdown.CodeColors{Text: Text}
	for k, c := range tokens {
		code.Tokens[k].Color = c
	}
	return &markdown.Theme{
		CodeFont: CodeFont, LineHeight: BodyLeading, CodeLineHeight: 1.36,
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
