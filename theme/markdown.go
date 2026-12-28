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
	syntax.TokenString:  GoodInk,
	syntax.TokenNumber:  pair("#9a5b13", "#e0b074"),
	syntax.TokenComment: Secondary,
}

// Diff 是差异视图的颜色，铺在卡片里的那一块（Inset）上：增是绿，减是红，和增减的数同一套。
func Diff() *editor.Theme {
	t := &editor.Theme{Background: Inset, Text: Label, LineNumber: Secondary, Added: GoodInk, Deleted: BadInk, Modified: Secondary, LineTint: 0.12, WordTint: 0.24,
		MatchingBracket: s.RGBA(0, 0, 0, 0.004)} // 只读的，不用框出光标旁的括号。全透明会被当成没写
	for k := range t.Tokens {
		t.Tokens[k].Color = Label
	}
	t.Tokens[syntax.TokenComment].Color = Secondary // 别的不上色，红绿只留给增和减
	return t
}

// em 是标准字号时的 v，换算成正文的几倍。框架按倍数排，字大了跟着放大。
func em(v float32) float32 { return v / SizeBody }

// Markdown 是鲸鱼的话的排法。字号不写，跟着窗口的正文字号走。标题和正文一样大，靠粗细和空白分开。
func Markdown() *markdown.Theme {
	code := &markdown.CodeColors{Text: Label}
	for k, c := range tokens {
		code.Tokens[k].Color = c
	}
	t := &markdown.Theme{
		CodeFont: CodeFont, LineHeight: LeadPassage, CodeLineHeight: leadCode,
		Text: Label, Muted: Secondary, Link: Link, Strong: Label, StrongWeight: s.Semibold,
		Code: Label, CodeBackground: Hover, CodeSize: em(SizeCode), InlineCodeSize: em(SizeCode), InlineCodePadding: em(Hair), InlineCodeMargin: em(Hair), InlineCodeTight: true,
		BlockSpacing: em(MD), ItemSpacing: em(XS), ListIndent: em(LG),
		QuoteBar: Separator, QuoteText: Secondary, QuoteBarWidth: Hair, Rule: Separator,
		CodeBlockBackground: Group, CodeBlockBorder: s.Transparent, CodeBlockRadius: RadiusCard, CodeBlockPadding: em(MD), CodeColors: code,
		TableRowsOnly: true, TableHeaderSize: em(SizeNote), TableHeaderText: Secondary, TableHeader: s.Transparent,
		TableBorder: Separator, TableCellPadding: [2]float32{em(MD), em(SM)}, Checkbox: Accent,
	}
	for i := range t.Headings {
		t.Headings[i] = markdown.HeadingStyle{Size: 1, Weight: s.Semibold, Color: Label, Top: em(LG), Bottom: em(XS)}
	}
	return t
}

// Steps 是一套做法的排法，和原文一行对一行：空一行就是一行那么高，几步之间不另外加空，也不缩得比原文多。
// 就地改的时候换成原文，字才还在原来的地方。
func Steps() *markdown.Theme {
	t := Markdown()
	t.Muted = Label
	t.BlockSpacing, t.ItemSpacing, t.ListIndent = LeadPassage, 0.001, 1 // 几步之间写 0 算没写，会用回默认的
	for i := range t.Headings {
		t.Headings[i].Top, t.Headings[i].Bottom = LeadPassage, 0
	}
	return t
}

// Document 是画廊里一篇 Markdown 的排法：和鲸鱼的话一套颜色，标题比正文大，分出层次。
func Document() *markdown.Theme {
	t := Markdown()
	for i, size := range []float32{1.6, 1.35, 1.15, 1, 1, 1} {
		t.Headings[i] = markdown.HeadingStyle{Size: size, Weight: s.Semibold, Color: Label, Top: em(LG), Bottom: em(SM)}
	}
	return t
}

// Source 是画廊里文字和代码的颜色，铺在纸上，四类字上色。
func Source() *editor.Theme {
	t := &editor.Theme{Background: Leaf, Text: Label, LineNumber: Secondary, MatchingBracket: s.RGBA(0, 0, 0, 0.004)}
	for k := range t.Tokens {
		t.Tokens[k].Color = Label
	}
	for k, c := range tokens {
		t.Tokens[k].Color = c
	}
	return t
}
