package chat

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Unpointed 是一句话没发出去，因为指着的几处找不到了。Why 按在 Draft.Points 里排第几记着缘故。
type Unpointed struct{ Why map[int]kit.Unpointed }

func (u *Unpointed) Error() string {
	return fmt.Sprintf("chat: these places cannot be pointed at: %v", u.Why)
}

// Point 把指着的一处放到输入框上面，光标跟过去接着写。已经在上面的不再放一次。
func (t *Thread) Point(p kit.Pointed) {
	if all := t.Points.Peek(); !slices.ContainsFunc(all, p.Same) {
		t.Points.Set(append(slices.Clone(all), p))
	}
	t.Focus()
}

// quoted 是对话里选中的字里鲸鱼说的那些，一条话算一处。你自己的话、卡片上的字和还在写的都不算。
func (t *Thread) quoted(box ui.Element) (out []kit.Pointed) {
	parts := box.SelectedTexts()
	if len(parts) == 0 {
		return nil
	}
	for _, l := range t.lines.Peek() {
		if l.kind != Whale || !l.done.Peek() {
			continue
		}
		var said []string
		for _, p := range parts {
			if text := strings.TrimSpace(string([]rune(p.Text)[p.Start:p.End])); text != "" && within(p.Element.Bounds(), l.el.Bounds()) {
				said = append(said, text)
			}
		}
		if len(said) > 0 {
			out = append(out, kit.Pointed{Message: l.id, Raw: strings.Join(said, "\n")})
		}
	}
	return out
}

// within 报告一段字是不是画在一行里。
func within(text, row ui.Rect) bool {
	mid := text.Y + text.H/2
	return text.H > 0 && mid >= row.Y && mid < row.Y+row.H
}

// unpoint 去掉一处。
func (t *Thread) unpoint(p kit.Pointed) {
	t.Points.Set(slices.DeleteFunc(slices.Clone(t.Points.Peek()), p.Same))
}

// refused 把没发出去的缘故写到那几处上，返回这个错说的是不是这件事。
func (t *Thread) refused(err error) bool {
	u, ok := err.(*Unpointed)
	if !ok {
		return false
	}
	all := slices.Clone(t.Points.Peek())
	for i, why := range u.Why {
		all[i].Why = why
	}
	t.Points.Set(all)
	return true
}

// clean 是要发出去的那几处，不带上次没发成的缘故。
func (t *Thread) clean() []kit.Pointed {
	all := slices.Clone(t.Points.Peek())
	for i := range all {
		all[i].Why = ""
	}
	return all
}

// points 是输入框上面指着的那几处，一处一块，写着号码和那一段。点一下回到那里，每个都能去掉。
func (t *Thread) points(peek *files.Peek) {
	ui.Dynamic(func() {
		all := t.Points.Get()
		if len(all) == 0 {
			return
		}
		ui.Row().Role(ui.RoleList).Label(locales.PointList()).Style(s.Gap(theme.SM), s.Wrap(true), s.Padding(theme.MD, theme.MD, theme.XS, theme.MD)).Children(func() {
			for i, p := range all {
				ui.Box().Role(ui.RoleListItem).Group().Style(s.Position(s.Relative)).Children(func() {
					t.pointChip(peek, p, i+1)
					pluck(locales.CommonRemoveNamed(told(p, i+1)), func() { t.unpoint(p); t.Focus() })
				})
			}
		})
	})
}

// told 是一处念出来怎么说。
func told(p kit.Pointed, n int) string {
	if p.Patch != nil {
		return kit.Say(locales.PointNumbered(n), p.Where)
	}
	return kit.Say(locales.PointNumbered(n), line1(p.Reads()))
}

// pointChip 是还没发出去的一处。没发成的，第二行写缘故。
func (t *Thread) pointChip(peek *files.Peek, p kit.Pointed, n int) {
	b := ui.ButtonBase().Label(told(p, n)).OnClick(func() { t.visit(peek, p) }).Style(s.Pressed(s.Background(theme.Held)), chipped())
	b.Children(func() {
		kit.PointNumber(func() string { return strconv.Itoa(n) })
		if p.Patch != nil && p.Patch.Crop != "" {
			f := peek.Spot(cropOf(p.Patch)).Frame(theme.PointThumb*theme.LookWide, theme.PointThumb)
			ui.Show(f.Shows, func() { f.Paint(s.Radius(theme.RadiusSmall)) }, func() {})
		}
		under := p.Where
		if p.Why != "" {
			under = p.Why.Says()
		}
		kit.Two(func() {
			if p.Patch != nil {
				ui.Text(locales.PointRegion()).Style(theme.Body, theme.OneLine)
				return
			}
			ui.Text(line1(p.Reads())).Style(theme.Body, theme.OneLine)
		}, func() {
			if under == "" {
				return
			}
			why := ui.Text(under).Style(theme.Note, theme.OneLine)
			if p.Why != "" { // 要你动手的一句，用正文的颜色
				why.Style(s.TextColor(theme.Label)).Role(ui.RoleAlert)
			}
		})
	})
	if p.Patch == nil && p.Shown+p.Raw != "" {
		b.Tooltip(clip(p.Reads(), theme.PointTip))
	}
}

// cropOf 是裁下来的那一块，形状已经知道，画之前就照它留地方。
func cropOf(p *kit.Patch) files.File {
	f := files.At(p.Crop)
	size := p.Cut().Size()
	f.Shape = files.Shape{W: float32(size.X), H: float32(size.Y)}
	return f
}

// visit 去看指着的那一处：文件就翻到那里，话就滚到那一条。
func (t *Thread) visit(peek *files.Peek, p kit.Pointed) {
	if p.Path == "" {
		t.Reveal(p.Message)
		return
	}
	f := files.At(p.Path)
	f.Whale = t.Whale
	peek.LookAt(f, p)
}

// pointed 是一句说过的话里指着的那几处，画在话的上面：字是原样的一段，圈的是裁下来的那一块。点一下去看那里。
func (v *Stage) pointed(t *Thread, all []kit.Pointed) {
	ui.Column().Style(s.Width(s.Fill), s.Align(s.End), s.Gap(theme.XS)).Children(func() {
		for i, p := range all {
			b := ui.ButtonBase().Label(told(p, i+1)).OnClick(func() { t.visit(v.Peek, p) }).Style(s.MaxWidth(s.Percent(theme.BubbleShare)), s.Pressed(s.Opacity(theme.Dimmed)))
			if p.Patch == nil {
				b.Style(s.Radius(theme.RadiusCard), s.Background(theme.Group), s.Padding(theme.SM, theme.MD), s.Gap(theme.SM), s.Align(s.Start), s.Justify(s.Start)).Children(func() {
					kit.Icon(kit.SymQuote, theme.IconRow, theme.Secondary)
					ui.Text(p.Reads()).Style(theme.Body, theme.Passage, s.TextColor(theme.Secondary), s.MaxLines(theme.PointLines), s.MinWidth(0))
				})
				continue
			}
			f := v.Peek.Spot(cropOf(p.Patch)).Frame(theme.PointLook*2, theme.PointLook)
			b.Style(s.Radius(theme.RadiusCard)).Children(func() {
				ui.Show(f.Shows, func() { f.Paint(s.Radius(theme.RadiusCard)) }, func() {
					ui.Row().Style(chipped()).Children(func() {
						badge(func() { kit.Icon(kit.SymRegion, theme.IconRow, theme.Secondary) })
						ui.Text(locales.PointRegion()).Style(theme.Body, theme.OneLine)
					})
				})
			})
		}
	})
}
