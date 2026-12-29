package memories

import (
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// row 是那一页里的一条，头尾两条带圆角，拼起来是一整块底。
type row struct {
	Memory
	first, last bool
}

// Page 是一头鲸鱼记住的全部，上面能搜。一条是正文加一行灰字，说从哪来、哪天记的。
// 行尾的「更多」和右键是同一张菜单：记对了说一声没错，时时记着，去看那句原话，记错了忘掉，忘掉的能撤销。
// at 是先滚到哪一条，show 去那句话，top 是上面被盖住多高。记着一件活怎么做的，点了用 way 打开那一篇。
func Page(whale, at int64, book Book, now func() time.Time, show, way func(id int64), top func() float32) {
	ms := kit.Follow(book.Watch, func() []Memory { return book.Memories(whale) })
	query := ui.NewSignal("")
	// 时时记着会自己变，不放进行里：只有菜单要它，打开菜单时再看。
	rows := ui.NewMemoFunc(func() []row {
		var out []row
		q := strings.ToLower(strings.TrimSpace(query.Get()))
		for _, m := range ms.Get() {
			if strings.Contains(strings.ToLower(m.Text+"\n"+m.Source+"\n"+m.Full), q) {
				m.Resident = false
				out = append(out, row{m, len(out) == 0, false})
			}
		}
		if len(out) > 0 {
			out[len(out)-1].last = true
		}
		return out
	}, slices.Equal)
	resident := func(id int64) bool {
		return slices.ContainsFunc(ms.Get(), func(m Memory) bool { return m.ID == id && m.Resident })
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.PaddingTop(top)).Children(func() {
		ui.Show(func() bool { return len(ms.Get()) > 0 }, func() {
			ui.Box().Style(s.Width(s.Fill), s.Padding(theme.SM, theme.PanelInset, theme.MD, theme.PanelInset), s.Shrink(0)).Children(func() {
				kit.SearchField(query, locales.MemorySearch()).AutoFocus().Style(s.Width(s.Fill))
			})
		})
		ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
			list := ui.List(rows, func(r row) int64 { return r.ID }, func(r row, _ ui.ListRow) {
				line(r, book, func() bool { return resident(r.ID) }, now, show, way)
			}).EstimatedRowHeight(theme.Row).Label(locales.HandMemory)
			list.AlwaysBounce()
			list.Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(0, theme.PanelInset, theme.LG, theme.PanelInset))
			if i := slices.IndexFunc(rows.Peek(), func(r row) bool { return r.ID == at }); i > 0 {
				list.ScrollTo(i, 0)
			}
		}, func() {
			ui.DynamicOn(func() bool { return len(ms.Get()) == 0 }, func(none bool) {
				if none {
					kit.Blank(kit.Memory, locales.MemoryNone(), locales.MemoryNoneDetail(), nil)
					return
				}
				kit.None(locales.CommonNotFound)
			})
		})
	})
}

// line 是一条：正文，底下一行灰字。记着一件活怎么做的整行是一颗按钮，去那一篇，行尾是箭头。
// 别的行尾是「更多」，键盘和读屏从它走到每一件能做的事。
func line(r row, book Book, resident func() bool, now func() time.Time, show, way func(id int64)) {
	m := r.Memory
	corner := func(on bool) float32 {
		if on {
			return theme.RadiusCard
		}
		return 0
	}
	a, b := corner(r.first), corner(r.last)
	menu := actions(m, book, resident, show)
	ui.Column().Style(s.Width(s.Fill), s.Background(theme.Group), s.Radius(a, a, b, b), s.Overflow(s.Clip)).Children(func() {
		under := func() { ui.Text(said(m, now())).Style(theme.Note, theme.Figures, theme.OneLine).TooltipTruncated() }
		if m.Full != "" { // 有全文的去它自己的那一篇
			kit.EntryButton(theme.RowTall, m.Text, func() { way(m.ID) }, func() { kit.Icon(kit.SymText, theme.IconRow, theme.Secondary) }, func() {
				kit.Two(func() { ui.Text(m.Text).Style(theme.Body, s.MaxLines(2)) }, under)
				kit.Arrow()
			}).ContextMenu(menu)
			return
		}
		kit.Still(theme.RowTall, func() {
			kit.Two(func() { ui.Text(m.Text).Style(theme.Body) }, under)
			kit.QuietMore(locales.MemoryMoreOf(m.Text), menu)
		}).ContextMenu(menu)
	})
}

// said 是列表里正文底下那一行灰字：从哪来、哪天，你说的后面跟着那句原话。
func said(m Memory, now time.Time) string {
	if m.Source == "" {
		return from(m, now)
	}
	return locales.MemoryQuoted(from(m, now), m.Source)
}

// from 是一条记忆从哪来的一句话。不是你说的不能写成你说的。
func from(m Memory, now time.Time) string {
	day := kit.Day(m.At, now)
	out := locales.MemoryFromYou(day)
	switch {
	case m.Full != "" && m.Origin == Inferred && m.Confirmed: // 收下的建议，全文你看过、点了头，字是它写的
		if out = locales.WayFromOffer(day); m.Shared {
			out = locales.MemoryShared(out)
		}
		return out
	case m.Full != "" && m.Origin == Said && m.Source != "":
		out = locales.WayFromSaid(day)
	case m.Origin == Inferred:
		out = locales.MemoryFromItself(day)
	case m.Origin == External:
		out = locales.MemoryFromOutside(day)
	case m.Source == "":
		out = locales.MemoryFromYouWritten(day)
	}
	if m.Confirmed {
		out = locales.MemoryConfirmed(out)
	}
	if m.Shared {
		out = locales.MemoryShared(out)
	}
	return out
}

// actions 是能对一条记忆做的事，行尾的「更多」和右键菜单都是它。不一定是你说的，「没错」和时时记着都不会成，
// 不给。它自己推断的还没确认，时时记着也不会成，「没错」就是让它时时记着。
func actions(m Memory, book Book, resident func() bool, show func(int64)) func(*ui.Menu) {
	return func(menu *ui.Menu) {
		if m.Origin != External && !m.Confirmed {
			menu.Item(locales.MemoryRight()).Icon(kit.MenuIcon(kit.SymApprove)).OnClick(func() { kit.Tell(locales.MemoryNotRight(), book.Confirm(m.ID)) })
		}
		if m.Origin == Said || m.Confirmed {
			on := resident()
			menu.Item(locales.MemoryAlwaysItem()).Checked(on).OnClick(func() { kit.Tell(locales.CommonNotChanged(), book.SetResident(m.ID, !on)) })
		}
		if m.Entry != 0 {
			menu.Item(locales.CommonSeeOriginal()).Icon(kit.MenuIcon(kit.SymVisit)).OnClick(func() { show(m.Entry) })
		}
		menu.Separator()
		menu.Item(locales.MemoryForget()).Icon(kit.MenuIcon(kit.SymDelete)).Danger().OnClick(func() { forget(m, book) })
	}
}
