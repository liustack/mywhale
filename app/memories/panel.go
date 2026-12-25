package memories

import (
	"maps"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// row 是那一页里的一条，头尾两条带圆角，拼起来是一整块底。
type row struct {
	Memory
	first, last bool
}

// Page 是一头鲸鱼记住的全部，上面能搜。点开一条看是你哪句话让它记的，记对了说一声没错，
// 记错了当场改掉或忘掉，忘掉的能撤销。at 是先点开哪一条，show 去那句话，top 是上面被盖住多高。
func Page(whale, at int64, book Book, now func() time.Time, show func(entry int64), top func() float32) {
	c := ui.Current()
	ms := kit.Follow(book.Watch, func() []Memory { return book.Memories(whale) })
	query := ui.NewSignal("")
	// 各开各的。点开一条就收起上面那条，这一条会从鼠标底下跑掉。
	open := ui.NewSignalFunc(map[int64]bool{at: true}, nil)
	forget := func(m Memory) {
		if err := book.Forget(m.ID); err != nil {
			kit.Tell("没忘掉", err)
			return
		}
		c.ToastAction("忘掉了「"+m.Text+"」", "撤销", func() { kit.Tell("没找回来", book.Restore(m.ID)) })
	}
	// 时时记着会自己变，不放进行里：行一重画，拨到一半的开关就跳了。
	rows := ui.NewMemoFunc(func() []row {
		var out []row
		q := strings.ToLower(strings.TrimSpace(query.Get()))
		for _, m := range ms.Get() {
			if strings.Contains(strings.ToLower(m.Text+"\n"+m.Source), q) {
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
				kit.SearchField(query, "搜它记住的").Style(s.Width(s.Fill))
			})
		})
		ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
			list := ui.List(rows, func(r row) int64 { return r.ID }, func(r row, _ ui.ListRow) {
				line(r, open, book, func() bool { return resident(r.ID) }, now, show, func() { forget(r.Memory) })
			}).EstimatedRowHeight(theme.Row).Label("记忆")
			list.AlwaysBounce()
			list.Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(0, theme.PanelInset, theme.LG, theme.PanelInset))
			if i := slices.IndexFunc(rows.Peek(), func(r row) bool { return r.ID == at }); i > 0 {
				list.ScrollTo(i, 0)
			}
		}, func() {
			ui.DynamicOn(func() bool { return len(ms.Get()) == 0 }, func(none bool) {
				if none {
					kit.Blank(kit.Memory, "还没记住什么", "你说过的要紧事，它会自己记下来。", nil)
					return
				}
				ui.Text("没找到").Style(theme.Body, s.TextColor(theme.Secondary), s.Width(s.Fill), s.TextAlign(s.Center), s.Padding(theme.XL, theme.PanelInset)).Role(ui.RoleStatus)
			})
		})
	})
}

// line 是一条，点开就地展开。
func line(r row, open *ui.Signal[map[int64]bool], book Book, resident func() bool, now func() time.Time, show func(entry int64), forget func()) {
	m, opened := r.Memory, func() bool { return open.Get()[r.ID] }
	corner := func(on bool) float32 {
		if on {
			return theme.RadiusCard
		}
		return 0
	}
	a, b := corner(r.first), corner(r.last)
	ui.Column().Style(s.Width(s.Fill), s.Background(theme.Group), s.Radius(a, a, b, b), s.Overflow(s.Clip)).Children(func() {
		if !r.first {
			kit.Rule(theme.MD)
		}
		kit.Line(m.Text, theme.Row, func() {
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
		}).Expanded(opened).ContextMenu(func(menu *ui.Menu) {
			if m.Entry != 0 {
				menu.Item("看原话").Icon(kit.MenuIcon("text.bubble")).OnClick(func() { show(m.Entry) })
			}
			if !m.Confirmed {
				menu.Item("没错").Icon(kit.MenuIcon("checkmark")).OnClick(func() { kit.Tell("没记下", book.Confirm(m.ID)) })
			}
			menu.Item("忘掉").Icon(kit.MenuIcon("trash")).Danger().OnClick(forget)
		})
		ui.Show(opened, func() { origin(m, book, resident, now(), show, forget) })
	})
}

// from 是一条记忆从哪来的一句话。不是你说的不能写成你说的。
func from(m Memory, now time.Time) string {
	out := "你" + kit.Day(m.At, now) + "说的"
	switch {
	case m.Origin == Inferred:
		out = "它" + kit.Day(m.At, now) + "自己推断的"
	case m.Origin == External:
		out = "它" + kit.Day(m.At, now) + "从外面的内容里记下的"
	case m.Source == "":
		out = "你" + kit.Day(m.At, now) + "写的"
	}
	if m.Confirmed {
		out += "，你确认过"
	}
	if m.Shared {
		out += "，在我的资料里"
	}
	return out
}

// origin 是一条记忆的来由和能对它做的事：那句原话、哪天说的，对不对，要不要时时记着。
func origin(m Memory, book Book, resident func() bool, now time.Time, show func(int64), forget func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.MD), s.Padding(0, theme.MD, theme.MD, theme.MD), kit.Arrive).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 0, theme.SM), s.BorderWidth(0, 0, 0, theme.Hair), s.BorderColor(theme.Separator), s.Gap(theme.Hair)).Children(func() {
			if m.Source != "" {
				ui.Text("「"+m.Source+"」").Style(theme.Note, s.TextColor(theme.Label))
			}
			ui.Text(from(m, now)).Style(theme.Note, theme.Figures)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
			ui.Text("时时记着").Style(theme.Body, s.Grow(1))
			on := kit.Mirror(resident)
			kit.Toggle(on, "时时记着："+m.Text, func() {
				if err := book.SetResident(m.ID, on.Peek()); err != nil {
					on.Set(!on.Peek())
					kit.Tell("没改成", err)
				}
			})
		})
		ui.Row().Style(s.Gap(theme.SM)).Children(func() {
			if !m.Confirmed {
				kit.SmallButton("没错", func() { kit.Tell("没记下", book.Confirm(m.ID)) })
			}
			if m.Entry != 0 {
				kit.SmallButton("看原话", func() { show(m.Entry) })
			}
			kit.SmallButton("忘掉", forget)
		})
	})
}
