package kit

import (
	"image"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Pointed 是你指着说的一处：一个文件里的一段字、几格表，图片或 PDF 一页上圈的一块，或者鲸鱼说过的话里的一段。
type Pointed struct {
	// Path 是哪个文件。指着的是话，就是空的，Message 是对话里的哪一条。
	Path    string
	Message int64

	// Raw 是原文，一字不差，At 是它在文件里从第几个字节起。Shown 是它读起来的样子，和 Raw 一样就空着。
	Raw   string
	At    int
	Shown string
	// Text 是指的时候那个文件的全文，还没发出去才有。
	Text string
	// Columns 是指了表里哪几列，Raw 是整行整行的时候才有。
	Columns []string
	// Where 是在哪，给人看的，一行。空着就是没什么好说。
	Where string

	// Patch 是圈的一块，指着字的时候是 nil。
	Patch *Patch

	// Why 是这一处没发出去的缘故，零值是没事。
	Why Unpointed
}

// Patch 是图片上的一块，按原图的像素，或者 PDF 一页上的一块，按页的点数，都从左上角算起。
// 没有宽高的是点了一下的一个点。
type Patch struct {
	X, Y, W, H    int
	Width, Height int // 整张多大
	Page          int // 第几页，从 1 起，图片是 0
	// Crop 是裁下来的那一块，一张 PNG 在哪。
	Crop string
	// Size 和 Changed 是圈的时候文件的样子，变过就不能照着发了。
	Size    int64
	Changed time.Time
}

// 点了一个点，裁的是它四周的一方：整张长边的几分之一，至少有这么多。
const (
	pointShare = 5
	pointLeast = 120
)

// Cut 是裁下来的那一块：圈的那一块自己，或者那个点的四周，不出整张的边。
func (p Patch) Cut() image.Rectangle {
	r := image.Rect(p.X, p.Y, p.X+p.W, p.Y+p.H)
	if p.W == 0 && p.H == 0 {
		half := max(max(p.Width, p.Height)/pointShare, pointLeast) / 2
		r = image.Rect(p.X-half, p.Y-half, p.X+half, p.Y+half)
	}
	return r.Intersect(image.Rect(0, 0, p.Width, p.Height))
}

// Unpointed 是一处没发出去的缘故。
type Unpointed string

const (
	PointGone    Unpointed = "gone"    // 那一段已经不在了，或者认不出是哪一处
	PointChanged Unpointed = "changed" // 图或者 PDF 改过了
	PointNoFile  Unpointed = "no_file"
	PointTooLong Unpointed = "too_long"
)

// Says 是写在那一处底下的一句。
func (u Unpointed) Says() string {
	switch u {
	case PointGone:
		return locales.PointGone()
	case PointChanged:
		return locales.PointChanged()
	case PointNoFile:
		return locales.PointNoFile()
	case PointTooLong:
		return locales.PointTooLong()
	}
	panic("kit: no such reason " + string(u))
}

// Reads 是那一处读起来的样子，圈的一块没有。
func (p Pointed) Reads() string {
	if p.Shown != "" {
		return p.Shown
	}
	return p.Raw
}

// Same 报告两处是不是同一处。
func (p Pointed) Same(q Pointed) bool {
	if (p.Patch == nil) != (q.Patch == nil) || p.Path != q.Path || p.Message != q.Message {
		return false
	}
	if p.Patch != nil {
		a, b := *p.Patch, *q.Patch
		a.Crop, b.Crop, a.Changed, b.Changed = "", "", time.Time{}, time.Time{}
		return a == b
	}
	return p.At == q.At && p.Raw == q.Raw && slices.Equal(p.Columns, q.Columns)
}

// Sent 是发出去以后留在对话里的样子：不带那个文件的全文。
func (p Pointed) Sent() Pointed {
	p.Text, p.Why = "", ""
	return p
}

// PointButton 是「说说这里」：选好了一段、圈好了一块，它浮在旁边，点了就引到输入框上面。
// 和「回到最新」是同一种胶囊。
func PointButton(do func()) ui.Element {
	b := ui.ButtonBase().Label(locales.PointHere()).OnClick(do)
	Glass(b, theme.RadiusRound).Style(s.Height(theme.Pt(theme.Toast)), s.Padding(0, theme.MD), s.Gap(theme.XS), s.Align(s.Center), s.Shrink(0), Tactile, Arrive)
	return b.Children(func() {
		Sheen(b, ui.NewSignal(false), func() bool { return false })
		Icon(SymPoint, theme.IconRow, theme.Label)
		ui.Text(locales.PointHere()).Style(theme.Body, theme.OneLine)
	})
}

// PointNote 是同一处的一句话：说不清指的是哪里时，换下那颗按钮。
func PointNote(words string) {
	Glass(ui.Row(), theme.RadiusRound).Role(ui.RoleStatus).Style(s.Height(theme.Pt(theme.Toast)), s.Padding(0, theme.MD), s.Align(s.Center), s.Shrink(0)).Children(func() {
		ui.Text(words).Style(theme.Body, theme.OneLine)
	})
}

// PointNumber 是一处的号码：输入框上面那一块和画面上那一圈写同一个。
func PointNumber(n func() string) {
	ui.Box().Style(s.Height(theme.PointNumber), s.MinWidth(theme.PointNumber), s.Padding(0, theme.XS), s.Radius(theme.RadiusRound), s.Background(theme.Accent), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(func() {
		ui.Text(n).Style(theme.Note, theme.Figures, s.TextColor(theme.OnAccent))
	})
}
