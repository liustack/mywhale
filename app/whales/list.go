package whales

import (
	"slices"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Roster 是界面手里的鲸群，跟着 Pod 变。
type Roster struct {
	Pod Pod
	Now func() time.Time
	All *ui.Signal[[]Whale]
}

// Find 找一头鲸鱼，绑定里读会跟着变。没有就是零值。
func (r *Roster) Find(id int64) Whale { return find(r.All.Get(), id) }

// Peek 同 Find，事件里用。
func (r *Roster) Peek(id int64) Whale { return find(r.All.Peek(), id) }

func find(all []Whale, id int64) Whale {
	if i := slices.IndexFunc(all, func(k Whale) bool { return k.ID == id }); i >= 0 {
		return all[i]
	}
	return Whale{}
}

// Line 是名字下面那一行：在忙就说在忙什么，不忙就是最新一句，还没说过话就是它的职责。
func (k Whale) Line() string {
	switch {
	case k.State.Busy() && k.Doing != "":
		return k.Doing
	case k.State.Busy():
		return StateName(k.State)
	case k.Last != "":
		return k.Last
	}
	return k.Duty
}

// Busy 报告它是不是正在想或正在干活。
func (st State) Busy() bool { return st == Thinking || st == Working }

// Actions 是列表里对一头鲸鱼能做的事。要用户再填点什么、再确认一下的，由窗口接过去。
type Actions struct {
	Rename func(Whale)
	Delete func(Whale)
}

// List 画鲸鱼列表。at 是选中的那头。
func List(r *Roster, at *ui.Signal[int64], do Actions) {
	ids := ui.NewMemoFunc(func() []int64 {
		all := r.All.Get()
		out := make([]int64, len(all))
		for i, k := range all {
			out[i] = k.ID
		}
		return out
	}, slices.Equal)
	list := ui.List(ids, func(id int64) int64 { return id }, func(id int64, row ui.ListRow) {
		k := ui.NewMemo(func() Whale { return r.Find(id) })
		row.Element().ContextMenu(func(m *ui.Menu) { menu(m, r, r.Peek(id), do) })
		r.row(k)
	}).RowHeight(theme.RowHeight).Select(at).SelectionColor(theme.Chosen).MoveAnimation(theme.Slide).
		RowLabel(func(id int64) string { return Describe(r.Find(id)) }).
		RowStyle(s.Of(s.Radius(theme.RadiusRow), s.Padding(0, theme.RowInset), s.Justify(s.Center))).
		Label("鲸鱼")
	list.AlwaysBounce()
	list.Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	ui.Effect(func() { list.RowHeight(theme.RowHeight * theme.Ratio()) })
}

// Looks 是现有鲸鱼的长相，新的一头避开它们的底色。
func (r *Roster) Looks() []Look {
	var out []Look
	for _, k := range r.All.Get() {
		out = append(out, k.Look)
	}
	return out
}

func (r *Roster) row(k *ui.Memo[Whale]) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(theme.RowInset), s.Align(s.Center)).Children(func() {
		ui.DynamicOn(func() string { return k.Get().Name }, func(name string) {
			Face(ui.Untrack(k.Get).Look, name, func() State { return k.Get().State }, theme.FaceRow)
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.Hair)).Children(func() {
			ui.Row().Style(s.Gap(theme.XS+1), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return k.Get().Name }).Style(theme.Item, theme.OneLine, s.MinWidth(0))
				ui.Show(func() bool { return k.Get().Pinned && !k.Get().Main }, func() { kit.Icon("pin.fill", theme.IconTick, theme.Tertiary) })
				ui.Spacer()
				ui.Text(func() string { return kit.When(k.Get().LastAt, r.Now()) }).Style(theme.Caption, theme.Figures, theme.OneLine, s.Shrink(0))
			})
			ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.Height(theme.Pt(theme.LineSmall))).Children(func() {
				ui.Text(func() string { return k.Get().Line() }).Style(theme.Small, theme.OneLine, s.Grow(1), s.MinWidth(0))
				ui.Show(func() bool { return k.Get().Waiting > 0 }, func() {
					kit.Count(func() string { return strconv.Itoa(k.Get().Waiting) }, true)
				}, func() {
					ui.Show(func() bool { return k.Get().Unread > 0 }, func() {
						kit.Count(func() string { return strconv.Itoa(k.Get().Unread) }, false)
					})
				})
			})
		})
	})
}

// Describe 是读屏念的一整行。
func Describe(k Whale) string {
	out := k.Name + "，" + StateName(k.State)
	if k.Waiting > 0 {
		out += "，" + strconv.Itoa(k.Waiting) + " 件等你处理"
	}
	if k.Unread > 0 {
		out += "，" + strconv.Itoa(k.Unread) + " 条没看"
	}
	return out + "。" + k.Line()
}

func menu(m *ui.Menu, r *Roster, k Whale, do Actions) {
	pin, icon := "置顶", "pin"
	if k.Pinned {
		pin, icon = "取消置顶", "pin.slash"
	}
	if !k.Main {
		m.Item(pin).Icon(kit.MenuIcon(icon)).OnClick(func() { kit.Tell("没改成", r.Pod.SetPinned(k.ID, !k.Pinned)) })
	}
	m.Item("改名…").Icon(kit.MenuIcon("pencil")).OnClick(func() { do.Rename(k) })
	if !k.Main {
		m.Separator()
		m.Item("删掉" + k.Name + "…").Icon(kit.MenuIcon("trash")).Danger().OnClick(func() { do.Delete(k) })
	}
}
