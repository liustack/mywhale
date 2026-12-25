package whales

import (
	"cmp"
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
	// Need 说一头鲸鱼在等你做什么，空着就是没在等。Stuck 说挡住它的是什么。
	Need  func(id int64) string
	Stuck func(Whale) string
	// Doubt 说它最新那句「做完了」里有什么没核对上，空着就是没有。
	Doubt func(Whale) string
	// Leaving 是正在删的那几头，删完才从列表里走。
	Leaving *ui.Signal[map[int64]bool]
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

// Line 是它此刻的近况：在忙就说在忙什么，不忙就是最新一句，还没说过话就是它的职责。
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

// under 是列表里名字下面那一行，从上往下取第一个成立的：正在删，在等你什么，被什么卡住，近况。
// 不点进去就知道轻重。
func (r *Roster) under(k Whale) (line string, stuck bool) {
	switch {
	case r.Leaving.Get()[k.ID]:
		return "正在删", false
	case r.Need(k.ID) != "":
		return r.Need(k.ID), false
	case k.State == Blocked:
		return r.Stuck(k), true
	case !k.State.Busy() && r.Doubt(k) != "":
		return r.Doubt(k), false
	}
	return k.Line(), false
}

// Under 是一头鲸鱼此刻的一句话。左栏、胶囊、搜索说的都是它。
func (r *Roster) Under(k Whale) string { line, _ := r.under(k); return line }

// Busy 报告它是不是正在想或正在干活。
func (st State) Busy() bool { return st == Thinking || st == Working }

// Actions 是列表里对一头鲸鱼能做的事。要用户再填点什么、再确认一下的，由窗口接过去。
type Actions struct {
	Edit   func(Whale)
	Delete func(Whale)
}

// List 画鲸鱼列表。at 是选中的那头。能拖着换顺序，菜单里也能一格一格挪。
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
		r.row(k, row)
	}).RowHeight(theme.WhaleRow).Select(at).SelectionColor(s.Transparent).MoveAnimation(theme.Slide).
		RowLabel(func(id int64) string { return r.Describe(r.Find(id)) }).
		RowStyle(s.Of(s.Radius(theme.RadiusRow), s.Justify(s.Center))).
		Reorder(func(rows []int, to int) { r.arrange(ui.MoveItems(ids.Peek(), rows, to)) }).
		Label("鲸鱼")
	list.AlwaysBounce()
	// 选中那行是强调色还是灰的，已经说了键盘在不在这里，不再给整列画框。
	list.FocusRing(false).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	ui.Effect(func() { list.RowHeight(theme.WhaleRow * theme.Ratio()) })
}

// Move 把一头鲸鱼往上（-1）或往下（1）挪一格，CanMove 报告挪不挪得动。
// 主鲸鱼一直在最上面，置顶的一直在没置顶的前面，挪不过去。
func (r *Roster) Move(id int64, step int) {
	all := r.All.Peek()
	i := slices.IndexFunc(all, func(k Whale) bool { return k.ID == id })
	if !movable(all, i, step) {
		return
	}
	ids := make([]int64, len(all))
	for j, k := range all {
		ids[j] = k.ID
	}
	ids[i], ids[i+step] = ids[i+step], ids[i]
	r.arrange(ids)
}

func (r *Roster) CanMove(id int64, step int) bool {
	all := r.All.Get()
	return movable(all, slices.IndexFunc(all, func(k Whale) bool { return k.ID == id }), step)
}

func movable(all []Whale, i, step int) bool {
	j := i + step
	return i >= 0 && j >= 0 && j < len(all) && !all[i].Main && !all[j].Main && all[i].Pinned == all[j].Pinned
}

// arrange 当场换好顺序，再交给 Pod。没换成就回到原来的。
func (r *Roster) arrange(ids []int64) {
	at := func(k Whale) int { return slices.Index(ids, k.ID) }
	rank := func(k Whale) int {
		switch {
		case k.Main:
			return 0
		case k.Pinned:
			return 1
		}
		return 2
	}
	now := slices.Clone(r.All.Peek())
	slices.SortStableFunc(now, func(a, b Whale) int { return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(at(a), at(b))) })
	r.All.Set(now)
	for i, k := range now {
		ids[i] = k.ID
	}
	if err := r.Pod.Reorder(ids); err != nil {
		r.All.Set(r.Pod.Whales())
		kit.Tell("没挪成", err)
	}
}

// Looks 是现有鲸鱼的长相，新的一头避开它们的底色。
func (r *Roster) Looks() []Look {
	var out []Look
	for _, k := range r.All.Get() {
		out = append(out, k.Look)
	}
	return out
}

// row 是一行：头像，名字和时间，底下一行近况。右端最多一个圆点，橙是在等你，蓝是有新的。
// 头像不带小标也不晃，一栏里有几头在忙也是安静的。选中的那行，键盘在这一列时是强调色底，
// 字和圆点都反白，键盘在别处时是灰底，字照旧。
func (r *Roster) row(k *ui.Memo[Whale], at ui.ListRow) {
	ink := func(usual s.Color) func() s.Color {
		return func() s.Color {
			if at.Focused() {
				return theme.OnAccent
			}
			return usual
		}
	}
	stuck := ui.NewMemo(func() bool { _, bad := r.under(k.Get()); return bad })
	leaving := func() bool { return r.Leaving.Get()[k.Get().ID] }
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(theme.RadiusRow), s.Padding(0, theme.SidebarLead-theme.SidebarInset), s.Gap(theme.SidebarInset), s.Align(s.Center), s.Background(kit.Picked(at.Selected, at.Focused)), s.Opacity(func() float32 {
		if leaving() {
			return theme.Dimmed
		}
		return 1
	})).Children(func() {
		ui.DynamicOn(func() string { return k.Get().Name }, func(name string) {
			Still(ui.Untrack(k.Get).Look, name, func() State { return k.Get().State }, theme.FaceRow)
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.Hair)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.XS), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return k.Get().Name }).Style(theme.Headline, theme.OneLine, s.MinWidth(0), s.TextColor(ink(theme.Label)))
				ui.DynamicOn(func() [2]bool { return [2]bool{k.Get().Pinned && !k.Get().Main, at.Focused()} }, func(on [2]bool) {
					if on[0] {
						kit.Icon("pin.fill", theme.IconTick, ui.Untrack(ink(theme.Tertiary)))
					}
				})
				ui.Spacer()
				ui.Text(func() string { return kit.When(k.Get().LastAt, r.Now()) }).Style(theme.Note, theme.Figures, theme.OneLine, s.Shrink(0), s.TextColor(ink(theme.Secondary)))
			})
			// 没有近况的不留空行，名字居中。
			ui.Show(func() bool { line, _ := r.under(k.Get()); return line != "" || dot(k.Get()) != none }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(theme.XS), s.Align(s.Center)).Children(func() {
					ui.DynamicOn(func() [2]bool { return [2]bool{stuck.Get(), at.Focused()} }, func(on [2]bool) {
						if on[0] {
							kit.Icon("exclamationmark.circle.fill", theme.IconNote, ui.Untrack(ink(theme.Bad)))
						}
					})
					ui.Text(func() string { line, _ := r.under(k.Get()); return line }).Style(theme.Note, theme.OneLine, s.Grow(1), s.MinWidth(0), s.TextColor(func() s.Color {
						switch {
						case stuck.Get():
							return ink(theme.Bad)()
						case r.Need(k.Get().ID) != "" && !leaving():
							return ink(theme.Label)()
						}
						return ink(theme.Secondary)()
					}))
					ui.Show(func() bool { return dot(k.Get()) != none }, func() {
						kit.Dot(func() s.Color {
							if dot(k.Get()) == waits {
								return ink(theme.Waiting)()
							}
							return ink(theme.Unseen)()
						})
					})
				})
			})
		})
	})
}

type mark uint8

const (
	none mark = iota
	waits
	unread
)

func dot(k Whale) mark {
	switch {
	case k.Waiting > 0:
		return waits
	case k.Unread+k.Aside.Unread > 0 || k.State == Done:
		return unread
	}
	return none
}

// Describe 是读屏念的一整行。
func (r *Roster) Describe(k Whale) string {
	out := Say(k.Name, StateName(k.State))
	if k.Waiting > 0 {
		out += "，" + strconv.Itoa(k.Waiting) + " 件等你处理"
	}
	if k.Unread > 0 {
		out += "，" + strconv.Itoa(k.Unread) + " 条没看"
	}
	if k.Aside.Unread > 0 {
		out += "，消息串里 " + strconv.Itoa(k.Aside.Unread) + " 条没看"
	}
	if line, _ := r.under(k); line != "" && line != StateName(k.State) {
		out += "。" + line
	}
	return out
}

func menu(m *ui.Menu, r *Roster, k Whale, do Actions) {
	if ui.Untrack(r.Leaving.Get)[k.ID] {
		return // 正在删，别的都不用做了
	}
	pin, icon := "置顶", "pin"
	if k.Pinned {
		pin, icon = "取消置顶", "pin.slash"
	}
	if !k.Main {
		m.Item(pin).Icon(kit.MenuIcon(icon)).OnClick(func() { kit.Tell("没改成", r.Pod.SetPinned(k.ID, !k.Pinned)) })
	}
	can := func(step int) bool { return ui.Untrack(func() bool { return r.CanMove(k.ID, step) }) }
	if can(-1) {
		m.Item("往上挪").Icon(kit.MenuIcon("arrow.up")).OnClick(func() { r.Move(k.ID, -1) })
	}
	if can(1) {
		m.Item("往下挪").Icon(kit.MenuIcon("arrow.down")).OnClick(func() { r.Move(k.ID, 1) })
	}
	m.Item("名字和职责…").Icon(kit.MenuIcon("pencil")).OnClick(func() { do.Edit(k) })
	if !k.Main {
		m.Separator()
		m.Item("删掉" + k.Name + "…").Icon(kit.MenuIcon("trash")).Danger().OnClick(func() { do.Delete(k) })
	}
}
