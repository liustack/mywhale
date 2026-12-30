package whales

import (
	"cmp"
	"math"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Roster 是界面手里的鲸群，跟着 Pod 变。
type Roster struct {
	Pod Pod
	Now func() time.Time
	// All 是左栏里的那些，Archived 是归档了的，Shelf 是那一组开着没有。
	All, Archived *ui.Signal[[]Whale]
	Shelf         *ui.Signal[bool]
	// Need 说一头鲸鱼在等你做什么，空着就是没在等。Stuck 说挡住它的是什么。
	Need  func(id int64) string
	Stuck func(Whale) string
	// Wants 报告它被卡住以后是不是要你给一样东西。会自己好的（断了网）不算在等你。
	Wants func(Whale) bool
	// Doubt 说它最新那句「做完了」里有什么没核对上，空着就是没有。
	Doubt func(Whale) string
	// Leaving 是正在删的那几头，删完才从列表里走。
	Leaving *ui.Signal[map[int64]bool]
	// Amending 报告键盘是不是在对话里就地改名字和目标的那张卡片里。
	Amending *ui.Signal[bool]
	// Lit 是刚建好的那一行，亮一下让你看见它在哪，0 是没有。
	Lit *ui.Signal[int64]
}

// NewRoster 读一遍 pod。别的那几个函数由窗口填。
func NewRoster(p Pod, now func() time.Time) *Roster {
	all := p.Whales()
	return &Roster{Pod: p, Now: now, All: ui.NewSignalFunc(Here(all), nil), Archived: ui.NewSignalFunc(Away(all), nil), Shelf: ui.NewSignal(false), Amending: ui.NewSignal(false), Lit: ui.NewSignal[int64](0)}
}

// Refresh 重读一遍，自己刚改了什么时用。别处变的 Watch 会说。
func (r *Roster) Refresh() {
	all := r.Pod.Whales()
	r.All.Set(Here(all))
	r.Archived.Set(Away(all))
	if len(r.Archived.Peek()) == 0 {
		r.Shelf.Set(false) // 下回再有，还是收着
	}
}

// Everyone 是全部鲸鱼，归档了的在后面。
func (r *Roster) Everyone() []Whale { return slices.Concat(r.All.Get(), r.Archived.Get()) }

// Find 找一头鲸鱼，归档了的也算，绑定里读会跟着变。没有就是零值。
func (r *Roster) Find(id int64) Whale { return find(id, r.All.Get(), r.Archived.Get()) }

// Main 是小鲸的号，还没建好是 0。
func (r *Roster) Main() int64 {
	for _, k := range r.All.Peek() {
		if k.Main {
			return k.ID
		}
	}
	return 0
}

// Peek 同 Find，事件里用。
func (r *Roster) Peek(id int64) Whale { return find(id, r.All.Peek(), r.Archived.Peek()) }

func find(id int64, in ...[]Whale) Whale {
	for _, all := range in {
		if i := slices.IndexFunc(all, func(k Whale) bool { return k.ID == id }); i >= 0 {
			return all[i]
		}
	}
	return Whale{}
}

// Named 是一头鲸鱼叫什么，不在里面就是空的。
func Named(id int64, all []Whale) string { return find(id, all).Name }

// Line 是它此刻的近况：在用电脑或浏览器最先说，在忙就说在忙什么，不忙就是最新一句，还没说过话就是它的目标。
func (k Whale) Line() string {
	switch {
	case k.Hands != "":
		return k.Hands
	case k.State.Busy() && k.Doing != "":
		return k.Doing
	case k.State.Busy():
		return StateName(k.State)
	case k.Last != "":
		return k.Last
	}
	return k.Duty
}

// Under 是一头鲸鱼此刻的一句话，从上往下取第一个成立的：正在删，在等你什么，被什么卡住，在用电脑或浏览器，
// 有结果等它接着做时在等什么，你推迟了几件，近况。
// 左栏、胶囊、搜索说的都是它，不点进去就知道轻重。
func (r *Roster) Under(k Whale) string {
	switch {
	case r.Leaving.Get()[k.ID]:
		return locales.WhaleDeleting()
	case r.Need(k.ID) != "":
		return r.Need(k.ID)
	case k.State == Blocked:
		return r.Stuck(k)
	case k.Hands != "":
		return k.Hands
	case !k.State.Busy() && k.Door != "":
		return k.Door
	case !k.State.Busy() && r.Doubt(k) != "":
		return r.Doubt(k)
	case !k.State.Busy() && k.PutOff > 0:
		return locales.WhalePutOff(k.PutOff)
	}
	return k.Line()
}

// Busy 报告它是不是正在想或正在干活。
func (st State) Busy() bool { return st == Thinking || st == Working }

// Actions 是列表里对一头鲸鱼能做的事。要用户再填点什么、再确认一下的，由窗口接过去。
type Actions struct {
	Edit, Delete, Archive, Unarchive func(Whale)
	// ArchiveDone 是「做成并归档」，Archive 是放下。
	ArchiveDone func(Whale)
	// Give 收到从别的应用拖到一头鲸鱼那一行上的文件和文件夹。
	Give func(id int64, files []string)
}

// shelf 是「已归档」那一行在列表里的号，哪头鲸鱼都不会是它。
const shelf int64 = math.MinInt64

// Home 画小鲸那一行，在左栏最上面，不在目标那一列里。它守的是你，不是目标之一，所以不随谁最近说话上下挪。
// 它是只有一行的一列，和目标那一列共用选中的那头，样子、右键、拖文件都和目标的一样。
func Home(r *Roster, at *ui.Signal[int64], do Actions) {
	ids := ui.NewMemoFunc(func() []int64 {
		if i := slices.IndexFunc(r.All.Get(), func(k Whale) bool { return k.Main }); i >= 0 {
			return []int64{r.All.Get()[i].ID}
		}
		return nil
	}, slices.Equal)
	var keys func() bool
	list := ui.List(ids, func(id int64) int64 { return id }, func(id int64, row ui.ListRow) {
		r.whaleRow(id, row, do, func() bool { return keys() })
	}).RowHeight(theme.WhaleRow).Select(at).SelectionColor(s.Transparent).
		RowLabel(func(id int64) string { return r.Describe(r.Find(id)) }).
		RowStyle(s.Of(s.Radius(theme.RadiusRow), s.Justify(s.Center))).
		Label(locales.SidebarHome())
	list.Style(s.Width(s.Fill), s.Shrink(0), s.Height(func() float32 { return float32(len(ids.Get())) * theme.Pt(theme.WhaleRow)() }))
	keys = list.FocusVisible
	ringOutside(list.Element, ids.Get, at.Get)
	ui.Effect(func() { list.RowHeight(theme.WhaleRow * theme.Ratio()) })
}

// whaleRow 是一头鲸鱼的一行：右键菜单，拖文件进来，画出来。
func (r *Roster) whaleRow(id int64, row ui.ListRow, do Actions, keys func() bool) {
	k := ui.NewMemo(func() Whale { return r.Find(id) })
	row.Element().ContextMenu(func(m *ui.Menu) { menu(m, r, r.Peek(id), do) })
	over := ui.NewSignal(false)
	busy := func() bool { return ui.Untrack(r.Leaving.Get)[id] } // 正在删，不接
	row.Element().OnFileDragOver(func(on bool) { over.Set(on && !busy()) }).OnFileDrop(func(files []string) {
		if !busy() {
			do.Give(id, files)
		}
	})
	r.row(k, row, over.Get, keys)
}

// List 画目标那一列，小鲸不在里面（见 Home）。at 是选中的那头。能拖着换顺序，菜单里也能一格一格挪。
// 归档了的跟在最后，一行标题，点了才列出来。标题在上，展开的在它底下，点的那一行不挪窝。
func List(r *Roster, at *ui.Signal[int64], do Actions) {
	var keys func() bool // 键盘是从 Tab 和方向键走进这一列的，不是点进来的。列表建好才接上
	ids := ui.NewMemoFunc(func() []int64 {
		var out []int64
		add := func(ks []Whale) {
			for _, k := range ks {
				if !k.Main {
					out = append(out, k.ID)
				}
			}
		}
		add(r.All.Get())
		if away := r.Archived.Get(); len(away) > 0 {
			out = append(out, shelf)
			if r.Shelf.Get() {
				add(away)
			}
		}
		return out
	}, slices.Equal)
	list := ui.List(ids, func(id int64) int64 { return id }, func(id int64, row ui.ListRow) {
		if id == shelf {
			r.shelf(row)
			return
		}
		r.whaleRow(id, row, do, func() bool { return keys() })
	}).Header(func(id int64) bool { return id == shelf }).RowHeight(theme.WhaleRow).Select(at).SelectionColor(s.Transparent).MoveAnimation(theme.Slide).
		RowLabel(func(id int64) string {
			if id == shelf {
				return locales.SidebarArchived()
			}
			return r.Describe(r.Find(id))
		}).
		RowStyle(s.Of(s.Radius(theme.RadiusRow), s.Justify(s.Center))).
		Reorder(func(rows []int, to int) { r.arrange(ui.MoveItems(ids.Peek(), rows, to)) }).
		Label(locales.SidebarWhales())
	list.AlwaysBounce()
	list.Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	keys = list.FocusVisible
	ringOutside(list.Element, ids.Get, at.Get)
	ui.Effect(func() { list.RowHeight(theme.WhaleRow * theme.Ratio()) })
}

// ringOutside 管键盘走进一列时那一圈画在哪。选中的那头在这一列里，只在它那行里画，见 row。
// 选中的在另一列（小鲸那一列和目标那一列共用一个选中），这一列没有哪行能画，就照系统的做法给整列画一圈。
func ringOutside(list ui.Element, ids func() []int64, at func() int64) {
	ui.Effect(func() { list.FocusRing(!slices.Contains(ids(), at())) })
}

// shelf 是「已归档」那一行。
func (r *Roster) shelf(row ui.ListRow) {
	b := ui.ButtonBase().Label(func() string { return locales.SidebarArchivedCount(len(r.Archived.Get())) }).Expanded(r.Shelf).OnClick(func() { r.Shelf.Set(!r.Shelf.Peek()) }).Group().
		Style(s.Width(s.Fill), s.Height(theme.Pt(theme.TrayRow)), s.Padding(0, theme.SidebarLead-theme.SidebarInset), s.Gap(theme.SM), s.Radius(theme.RadiusRow), s.Align(s.Center), s.Justify(s.Start), s.Background(theme.Sidebar), s.Pressed(s.Background(theme.Held)))
	b.Children(func() {
		ui.Box().Style(s.Width(theme.SideGlyph), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(func() { kit.Chevron(r.Shelf.Get) })
		ui.Text(locales.SidebarArchived).Style(theme.Section, theme.OneLine)
	})
	row.Element().Style(s.Justify(s.End))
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
	now := slices.Clone(r.All.Peek()) // 归档了的不排，拖它、拖到它那里都不算数
	slices.SortStableFunc(now, func(a, b Whale) int { return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(at(a), at(b))) })
	r.All.Set(now)
	ids = ids[:0]
	for _, k := range now {
		ids = append(ids, k.ID)
	}
	if err := r.Pod.Reorder(ids); err != nil {
		r.Refresh()
		kit.Tell(locales.WhaleNotMoved(), err)
	}
}

// row 是一行：头像，名字和时间，底下一行近况。右端最多一个圆点，橙是在等你，蓝是有新的。
// 头像不带小标也不晃，一栏里有几头在忙也是安静的。选中的那行照边栏的做法（kit.Picked、kit.KeyRing），
// keys 是键盘从 Tab 走进了这一列。
// 只有拖着文件停在一行上，那行才是强调色底，字和圆点反白，松手就给它。近况那行不管轻重都是次要色，轻重看圆点。
func (r *Roster) row(k *ui.Memo[Whale], at ui.ListRow, over, keys func() bool) {
	lit := over
	chosen := func() bool { return over() || at.Selected() }
	ink := func(usual s.Color) func() s.Color {
		return func() s.Color {
			if lit() {
				return theme.OnAccent
			}
			return usual
		}
	}
	leaving := func() bool { return r.Leaving.Get()[k.Get().ID] }
	body := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(theme.RadiusRow), s.Padding(0, theme.SidebarLead-theme.SidebarInset), s.Gap(theme.SidebarInset), s.Align(s.Center), s.Position(s.Relative), s.Background(kit.Picked(chosen, lit)), s.Opacity(func() float32 {
		if leaving() {
			return theme.Dimmed
		}
		return 1
	}))
	body.Children(func() {
		// 刚建好的那一行亮一下，再慢慢退回去。选中的那行本来就看得见，不再亮。
		ui.Box().AccessHidden(true).IgnoreInput(func() bool { return true }).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Radius(theme.RadiusRow), s.Background(theme.Held),
			ui.Animate(&ui.Transition{Animation: theme.Dawn, Opacity: true}), s.Opacity(func() float32 {
				if r.Lit.Get() == k.Get().ID && !chosen() {
					return 1
				}
				return 0
			}))
		kit.KeyRing(at, keys, lit)
		name := func() string { return k.Get().Name }
		Still(ui.Untrack(k.Get).Look, name, func() State { return k.Get().State }, theme.FaceRow)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.Hair)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.XS), s.Align(s.Center)).Children(func() {
				kit.Renamed(ui.Text(name)).Style(theme.Headline, theme.OneLine, s.MinWidth(0), s.TextColor(ink(theme.Label)))
				ui.DynamicOn(func() [2]bool { return [2]bool{k.Get().Pinned && !k.Get().Main, lit()} }, func(on [2]bool) {
					if on[0] {
						kit.Icon(kit.SymPinned, theme.IconTick, ui.Untrack(ink(theme.Tertiary)))
					}
				})
				ui.Spacer()
				ui.Text(func() string { return kit.When(k.Get().LastAt, r.Now()) }).Style(theme.Note, theme.Figures, theme.OneLine, s.Shrink(0), s.TextColor(ink(theme.Secondary)))
			})
			// 没有近况的不留空行，名字居中。
			ui.Show(func() bool { return r.Under(k.Get()) != "" || r.dot(k.Get()) != 0 }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(theme.XS), s.Align(s.Center)).Children(func() {
					ui.Text(func() string { return r.Under(k.Get()) }).Style(theme.Note, theme.OneLine, s.Grow(1), s.MinWidth(0), s.TextColor(ink(theme.Secondary)))
					ui.Show(func() bool { return r.dot(k.Get()) != 0 }, func() {
						kit.Dot(k.Peek().Name, func() kit.Tone { return r.dot(k.Get()) }, lit)
					})
				})
			})
		})
	})
}

// dot 是一行右端的那个圆点，没有就是 0。在等你的压过有新的，一行只有一个。
func (r *Roster) dot(k Whale) kit.Tone {
	switch {
	case k.Waiting > 0 || k.State == Blocked && r.Wants(k):
		return kit.Asks
	case k.Unread > 0 || k.State == Done:
		return kit.News
	}
	return 0
}

// Describe 是读屏念的一整行。
func (r *Roster) Describe(k Whale) string {
	out := kit.Say(k.Name, StateName(k.State))
	if k.Waiting > 0 {
		out = kit.Say(out, locales.WhaleWaiting(k.Waiting))
	}
	if k.Unread > 0 {
		out = kit.Say(out, locales.WhaleUnread(k.Unread))
	}
	if line := r.Under(k); line != "" && line != StateName(k.State) {
		out = locales.WhaleDescribed(out, line)
	}
	return out
}

func menu(m *ui.Menu, r *Roster, k Whale, do Actions) {
	if ui.Untrack(r.Leaving.Get)[k.ID] {
		return // 正在删，别的都不用做了
	}
	pin, icon := locales.MenuPin(), kit.SymPin
	if k.Pinned {
		pin, icon = locales.MenuUnpin(), kit.SymUnpin
	}
	if !k.Main && !k.Archived {
		m.Item(pin).Icon(kit.MenuIcon(icon)).OnClick(func() { kit.Tell(locales.CommonNotChanged(), r.Pod.SetPinned(k.ID, !k.Pinned)) })
	}
	can := func(step int) bool { return ui.Untrack(func() bool { return r.CanMove(k.ID, step) }) }
	if can(-1) {
		m.Item(locales.MenuMoveUp()).Icon(kit.MenuIcon(kit.SymUp)).OnClick(func() { r.Move(k.ID, -1) })
	}
	if can(1) {
		m.Item(locales.MenuMoveDown()).Icon(kit.MenuIcon(kit.SymDown)).OnClick(func() { r.Move(k.ID, 1) })
	}
	m.Item(locales.CommonEdit()).Icon(kit.MenuIcon(kit.SymEdit)).OnClick(func() { do.Edit(k) })
	if !k.Main {
		m.Separator()
		if k.Archived {
			m.Item(locales.MenuUnarchive()).Icon(kit.MenuIcon(kit.SymUnarchive)).OnClick(func() { do.Unarchive(k) })
		} else {
			if k.Doable() {
				m.Item(locales.MenuArchiveDone()).Icon(kit.MenuIcon(kit.SymFinish)).OnClick(func() { do.ArchiveDone(k) })
			}
			m.Item(locales.MenuArchive()).Icon(kit.MenuIcon(kit.SymArchive)).OnClick(func() { do.Archive(k) })
		}
		m.Item(locales.MenuDelete()).Icon(kit.MenuIcon(kit.SymDelete)).Danger().OnClick(func() { do.Delete(k) })
	}
}
