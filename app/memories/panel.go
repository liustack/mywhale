package memories

import (
	"maps"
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

// Page 是一头鲸鱼记住的全部，上面能搜。点开一条看是你哪句话让它记的，记对了说一声没错，
// 记错了当场改掉或忘掉，忘掉的能撤销。at 是先点开哪一条，show 去那句话，top 是上面被盖住多高。
// 记着一件活怎么做的，点了用 way 打开那一篇。
func Page(whale, at int64, book Book, now func() time.Time, show, way func(id int64), top func() float32) {
	ms := kit.Follow(book.Watch, func() []Memory { return book.Memories(whale) })
	query := ui.NewSignal("")
	// 各开各的。点开一条就收起上面那条，这一条会从鼠标底下跑掉。
	open := ui.NewSignalFunc(map[int64]bool{at: true}, nil)
	// 时时记着会自己变，不放进行里：行一重画，拨到一半的开关就跳了。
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
				line(r, open, book, func() bool { return resident(r.ID) }, now, show, way)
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

// line 是一条，点开就地展开。
func line(r row, open *ui.Signal[map[int64]bool], book Book, resident func() bool, now func() time.Time, show, way func(id int64)) {
	m, opened := r.Memory, func() bool { return open.Get()[r.ID] }
	corner := func(on bool) float32 {
		if on {
			return theme.RadiusCard
		}
		return 0
	}
	a, b := corner(r.first), corner(r.last)
	ui.Column().Style(s.Width(s.Fill), s.Background(theme.Group), s.Radius(a, a, b, b), s.Overflow(s.Clip)).Children(func() {
		menu := func(menu *ui.Menu) {
			if m.Entry != 0 {
				menu.Item(locales.CommonSeeOriginal()).Icon(kit.MenuIcon(kit.SymVisit)).OnClick(func() { show(m.Entry) })
			}
			if !m.Confirmed {
				menu.Item(locales.MemoryRight()).Icon(kit.MenuIcon(kit.SymApprove)).OnClick(func() { kit.Tell(locales.MemoryNotRight(), book.Confirm(m.ID)) })
			}
			menu.Item(locales.MemoryForget()).Icon(kit.MenuIcon(kit.SymDelete)).Danger().OnClick(func() { forget(m, book) })
		}
		if m.Full != "" { // 有全文的不就地展开，去它自己的那一篇
			kit.EntryButton(theme.Row, m.Text, func() { way(m.ID) }, func() { kit.Icon(kit.SymText, theme.IconRow, theme.Secondary) }, func() {
				ui.Text(m.Text).Style(theme.Body, s.MaxLines(2), s.Grow(1), s.MinWidth(0))
				kit.Arrow()
			}).ContextMenu(menu)
			return
		}
		kit.Opener(m.Text, opened, func() {
			now := maps.Clone(open.Peek())
			now[m.ID] = !now[m.ID]
			open.Set(now)
		}, func() {
			ui.Text(m.Text).Style(theme.Body, s.Grow(1), s.MinWidth(0), s.Dynamic(func() s.Attr {
				if opened() {
					return s.MaxLines(0)
				}
				return s.MaxLines(2)
			}))
		}).ContextMenu(menu)
		kit.Reveal(opened, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(theme.MD), s.Padding(0, theme.MD, theme.MD, 0), s.PaddingLeft(kit.Start(theme.Lead))).Children(func() {
				about(m, book, resident, now(), show, func() { forget(m, book) })
			})
		})
	})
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

// about 是一条记忆的来由和能对它做的事：那句原话、哪天说的，对不对，要不要时时记着。
func about(m Memory, book Book, resident func() bool, now time.Time, show func(int64), forget func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.Hair)).Children(func() {
		if m.Source != "" {
			ui.Text(locales.MemoryQuote(m.Source)).Style(theme.Note, s.TextColor(theme.Label))
		}
		ui.Text(from(m, now)).Style(theme.Note, theme.Figures)
	})
	ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
		ui.Text(locales.MemoryAlways).Style(theme.Body, s.Grow(1))
		on := kit.Mirror(resident)
		kit.Toggle(on, locales.MemoryAlwaysOf(m.Text), func() {
			if err := book.SetResident(m.ID, on.Peek()); err != nil {
				on.Set(!on.Peek())
				kit.Tell(locales.CommonNotChanged(), err)
			}
		})
	})
	ui.Row().Style(s.Gap(theme.SM)).Children(func() {
		if !m.Confirmed {
			kit.SmallButton(locales.MemoryRight(), func() { kit.Tell(locales.MemoryNotRight(), book.Confirm(m.ID)) })
		}
		if m.Entry != 0 {
			kit.SmallButton(locales.CommonSeeOriginal(), func() { show(m.Entry) })
		}
		kit.SmallButton(locales.MemoryForget(), forget)
	})
}
