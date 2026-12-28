package kit

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// Shelf 是放一批东西的窗口：左边一列，右边是选中的那一个。技能和连接器都用它。
type Shelf struct {
	Label func() string // 读屏念左边那一列叫什么
	// All 是能选的每一个，Rows 是左边从上到下的行：搜过的只剩搜到的，分组标题也在里面。
	All, Rows func() []int64
	Head      func(id int64) bool // 哪几行是分组标题，没有分组就是 nil
	Look      func(id int64) ShelfLook
	High      float32           // 一行多高
	At        *ui.Signal[int64] // 选中的那一个，0 是一个都没有
	Menu      func(id int64, m *ui.Menu)

	// Query 是搜索框里的字，不能搜就是 nil。Find 是框里的提示，Lost 是搜不到时说的。
	Query      *ui.Signal[string]
	Find, Lost func() string

	New   func() string // 左上角加号叫什么，不能新建就是 nil
	Fresh func()

	Action func(id int64) // 右边那条工具栏的右端
	Page   func(id int64)
	Blank  func() // 一个都没有时右边画什么，总有的就是 nil

	// Tail 紧接在左边最后一行底下，Tailed 是这会儿有没有它。没有这回事就都是 nil。
	Tail   func()
	Tailed func() bool
}

// ShelfLook 是左边一行此刻的样子。State 是出了事才写的两三个字。
type ShelfLook struct {
	Title, Under, State string
	Icon                string
	Busy                bool
}

// View 画整个窗口的内容。选中的那个没了，就停在顶上来的那一个。
func (o Shelf) View() {
	all := ui.NewMemoFunc(o.All, slices.Equal)
	ui.WatchFunc(all.Get, func(now, was []int64) {
		at := o.At.Peek()
		switch {
		case slices.Contains(now, at):
		case len(now) == 0:
			o.At.Set(0)
		default:
			o.At.Set(now[min(max(slices.Index(was, at), 0), len(now)-1)])
		}
	}, slices.Equal)
	// 刚建好的那个，列表还没跟上的一瞬间先什么都不画。
	at := ui.NewMemo(func() int64 {
		if id := o.At.Get(); slices.Contains(all.Get(), id) {
			return id
		}
		return 0
	})
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas)).Children(func() {
		o.side(all.Get)
		ui.Box().Style(s.Width(theme.Line), s.Height(s.Fill), s.Background(theme.Separator), s.Shrink(0))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Position(s.Relative)).Children(func() {
			ui.DynamicOn(at.Get, func(id int64) {
				if id != 0 {
					o.Page(id)
				}
			})
			if o.Blank != nil {
				ui.Show(func() bool { return len(all.Get()) == 0 }, o.Blank)
			}
			ui.Row().DragWindow().Style(s.Position(s.Absolute), s.ZIndex(1), s.Top(0), s.Left(0), s.Right(0), s.Height(theme.BarHeight), s.Padding(0, theme.LG), s.Gap(theme.SM), s.Align(s.Center), Recede()).Children(func() {
				ui.DynamicOn(at.Get, func(id int64) {
					if id == 0 {
						return
					}
					ui.Text(func() string { return o.Look(id).Title }).Style(theme.PageTitle, theme.OneLine, s.Grow(1), s.MinWidth(0), s.PaddingLeft(theme.MD)).Role(ui.RoleHeading)
					o.Action(id)
				})
			})
		})
	})
}

// AddLine 是左边那一列里新建一个的那行，写在 Tail 里：和别的行一样高，加号排在图标那一列。
func (o Shelf) AddLine(label string) {
	AddLine(label, o.Fresh).Style(s.MinHeight(0), s.Height(theme.Pt(o.High)), s.Padding(0, theme.SidebarLead-theme.SidebarInset), s.Radius(theme.RadiusRow))
}

// side 是左边那一列。选中的那行照边栏的做法（Picked、KeyRing），和主窗口的左栏一样。
func (o Shelf) side(all func() []int64) {
	var keys func() bool // 键盘是从 Tab 和方向键走进这一列的，不是点进来的。列表建好才接上
	active := ui.Current().WindowActive()
	ground := func() s.Color {
		if active.Get() {
			return theme.Sidebar
		}
		return theme.SidebarBehind
	}
	ui.Column().Style(s.Width(theme.Pt(theme.LibrarySide)), s.MaxWidth(s.Percent(42)), s.Height(s.Fill), s.Shrink(0), s.Padding(0, theme.SidebarInset, theme.SM, theme.SidebarInset), s.Background(ground)).Children(func() {
		ui.Row().DragWindow().Style(s.Width(s.Fill), s.Height(theme.BarHeight), s.Shrink(0), s.Align(s.Center), s.Justify(s.End), Recede()).Children(func() {
			if o.New != nil {
				ToolButton(SymAdd, o.New(), o.Fresh)
			}
		})
		if o.Query != nil {
			ui.Show(func() bool { return len(all()) > 0 }, func() {
				f := SearchField(o.Query, o.Find()).AutoFocus() // 有搜索框的一进来光标就在里面，上下键照样换选中的，和 ⌘K 一样
				f.OnKey(func(k ui.KeyEvent) bool {
					switch {
					case k.Key == ui.KeyDown && k.Mods == 0:
						o.step(1)
					case k.Key == ui.KeyUp && k.Mods == 0:
						o.step(-1)
					default:
						return false
					}
					return true
				})
				f.Style(s.Width(s.Fill), s.Margin(0, 0, theme.SM, 0), s.Shrink(0))
				ui.Shortcut(ui.Cmd, ui.KeyF, func() { f.Focus() })
			})
			ui.Show(func() bool { return len(all()) > 0 && len(o.Rows()) == 0 }, func() {
				None(o.Lost)
			})
		}
		rows := ui.NewMemoFunc(o.Rows, slices.Equal)
		list := ui.List(rows, func(id int64) int64 { return id }, func(id int64, row ui.ListRow) { o.row(id, row, func() bool { return keys() }) }).Select(o.At).SelectionColor(s.Transparent).
			RowLabel(func(id int64) string { l := o.Look(id); return Say(l.Title, l.Under, l.State) }).
			RowStyle(s.Of(s.Radius(theme.RadiusRow), s.Justify(s.Center))).RowHeight(o.High)
		if o.Head != nil {
			list.Header(o.Head)
		}
		ui.Effect(func() { list.RowHeight(o.High * theme.Ratio()) })
		ui.WatchFunc(func() [2]any { return [2]any{o.At.Get(), len(rows.Get())} }, func([2]any, [2]any) {
			if i := slices.Index(rows.Peek(), o.At.Peek()); i >= 0 {
				list.ScrollTo(i, 0)
			}
		}, func(a, b [2]any) bool { return a == b })
		// 不给整列画框。键盘走进来时只在选中的那行里画一圈，见 row。
		list.Label(o.Label).FocusRing(false).Style(s.MinHeight(0), s.Width(s.Fill), s.Dynamic(func() s.Attr {
			if o.Tailed != nil && o.Tailed() { // 列表只占它那几行，底下的才接得上
				return s.Height(float32(len(rows.Get())) * o.High * theme.Ratio())
			}
			return s.Grow(1)
		}))
		keys = list.FocusVisible
		if o.Query == nil {
			list.AutoFocus()
		}
		if o.Tail != nil {
			ui.Show(o.Tailed, o.Tail)
		}
	})
}

// step 换到上一个（-1）或下一个（1），到头了就停在那。
func (o Shelf) step(way int) {
	ids := slices.DeleteFunc(slices.Clone(ui.Untrack(o.Rows)), func(id int64) bool { return o.Head != nil && o.Head(id) })
	if len(ids) == 0 {
		return
	}
	i := slices.Index(ids, o.At.Peek())
	o.At.Set(ids[min(max(i+way, 0), len(ids)-1)])
}

func (o Shelf) row(id int64, row ui.ListRow, keys func() bool) {
	look := func() ShelfLook { return o.Look(id) }
	lead := s.Padding(0, theme.SidebarLead-theme.SidebarInset)
	if o.Head != nil && o.Head(id) {
		ui.Text(func() string { return look().Title }).Style(theme.Section, lead, s.PaddingBottom(theme.XS)).Role(ui.RoleHeading)
		row.Element().Style(s.Justify(s.End), s.Align(s.Start))
		return
	}
	plain := func() bool { return false } // 选中了也只是灰底，字、图标和右端的字照旧
	if o.Menu != nil {
		row.Element().ContextMenu(func(m *ui.Menu) { o.Menu(id, m) })
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(theme.RadiusRow), lead, s.Gap(theme.SM), s.Align(s.Center), s.Background(Picked(row.Selected, plain))).Children(func() {
		KeyRing(row, keys, plain)
		ui.DynamicOn(func() string { return look().Icon }, func(icon string) {
			if icon != "" { // 图标有宽有窄，放进一样宽的格子里，名字才对得齐
				ui.Box().Style(s.Width(theme.Pt(theme.LeadBox)), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(func() { SideIcon(icon, plain) })
			}
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.Hair)).Children(func() {
			ui.Text(func() string { return look().Title }).Style(theme.Body, theme.OneLine, s.TextColor(theme.Label))
			ui.Show(func() bool { return look().Under != "" }, func() {
				ui.Text(func() string { return look().Under }).Style(theme.Note, theme.OneLine, s.TextColor(theme.Secondary))
			})
		})
		ui.Show(func() bool { return look().Busy }, func() { Busy(theme.SpinSmall) })
		ui.Show(func() bool { return look().State != "" }, func() {
			Tally(func() string { return look().State }, plain).Style(s.FontSize(theme.Pt(theme.SizeNote)))
		})
	})
}
