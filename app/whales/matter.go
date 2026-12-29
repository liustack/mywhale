package whales

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Matter 是一头鲸鱼给自己写下的：叫什么，目标是什么。这一回没动的那样空着。
type Matter struct {
	Name, Duty string
	Again      bool // 原来就有名字，是你要它改的
	// Back 是这一回能改回去。头一次写下目标的那一回没有，改回去它就什么都没守着了。
	Back bool
	// Backed 是你已经把这一回改回去了，那一行只是历史。
	Backed bool
	// Kind 和 DoneWhen 是这一回写下的目标怎么算数，没写的空着。Keep 是目标一直守着，
	// 「怎么算成」那句换个说法。
	Kind     Kind
	DoneWhen string
	Keep     bool
	// Main 是小鲸：它有自己的名字，别的鲸鱼写下的是目标的代号。
	Main bool
}

// Counts 是那一行底下写怎么算数的几句，这一回没写的没有。
func (m Matter) Counts() (out []string) {
	if m.Kind != Unknown {
		out = append(out, locales.OneThingCounts(m.Kind.Name()))
	}
	if m.DoneWhen != "" {
		k := m.Kind
		if m.Keep {
			k = Kept
		}
		out = append(out, doneWhen(k, m.DoneWhen))
	}
	return out
}

// Words 是对话里那一行的两排字，底下一排可以没有。只写了怎么算数的，上面一排是那一句。
func (m Matter) Words() (top, under string) {
	switch {
	case m.Name == "" && m.Duty == "":
		if counts := m.Counts(); len(counts) > 0 {
			return counts[0], ""
		}
		return "", ""
	case m.Name == "":
		return locales.OneThingLooksAfter(m.Duty), ""
	case m.Main:
		top = locales.OneThingMainRenamed(m.Name)
	case m.Again:
		top = locales.OneThingRenamed(m.Name)
	default:
		top = locales.OneThingNamed(m.Name)
	}
	if m.Duty != "" {
		under = locales.OneThingLooksAfter(m.Duty)
	}
	return top, under
}

// Said 是对话里那一行开头的那句。
func (m Matter) Said() string { top, _ := m.Words(); return top }

// Amending 是对话里那一行改到一半的样子。滚走了再回来，写的字还在。
type Amending struct {
	on *ui.Signal[bool]
	f  *form
}

// NewAmending 做一个没在改的。
func NewAmending() *Amending { return &Amending{on: ui.NewSignal(false)} }

// MatterLine 是对话里「已命名为…」那一行。latest 报告它是不是最近的一行：最近的写着这头鲸鱼此刻的
// 名字和目标，点一下就地改，更早的只是历史，写着当时的。改回了的也只是历史。
// still 在那一行变高变矮之前叫，点的地方不从鼠标底下跑掉。done 是改完了，焦点该回去了。
// back 把这一回改回去，was.Back 是真的才有那个按钮。
func (r *Roster) MatterLine(id int64, was Matter, latest func() bool, a *Amending, still, done, back func()) {
	current := func() bool { return latest() && !was.Backed }
	was.Main = r.Peek(id).Main
	now := func() Matter {
		if !current() {
			return was
		}
		k, m := r.Find(id), was
		if m.Name != "" {
			m.Name = k.Name
		}
		if m.Duty != "" {
			m.Duty = k.Duty
		}
		if m.Name == "" && m.Duty == "" { // 只写了目标，后来又被你清空了
			return was
		}
		return m
	}
	top := func() string { return now().Said() }
	under := func() string { _, u := now().Words(); return u }
	said := func() {
		ui.Show(func() bool { return under() != "" }, func() { kit.Plainly(under) })
		counts := was.Counts()
		if was.Name == "" && was.Duty == "" && len(counts) > 0 {
			counts = counts[1:] // 第一句在上面一排
		}
		for _, c := range counts {
			kit.Plainly(c)
		}
	}
	column := s.Of(s.Align(s.Center), s.Gap(theme.Hair), s.MaxWidth(s.Percent(theme.BubbleShare)))
	box := ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), ui.Animate(&ui.Transition{Animation: theme.Slide, Height: true}))
	box.Children(func() {
		ui.DynamicOn(func() [2]bool { return [2]bool{current(), a.on.Get()} }, func(at [2]bool) {
			switch {
			case !at[0]:
				ui.Column().Style(column).Role(ui.RoleStatus).Children(func() { kit.Plainly(top); said() })
			case at[1]:
				a.f.card()
				// 小窗口里它会长到输入框底下去，跟着它长。要露的是它的底边和底下那一截：这样它是最后
				// 一条时就到了底，「回到最新」不会压在「存储」上。整张连底下那一截一起露的话，窗口矮得
				// 只差这一截装不下时，停下的地方是顶对齐，离底还差着。
				ui.Watch(box.Size().Get, func(z, _ ui.Size) { box.Reveal(ui.Rect{Y: z.Height, W: z.Width, H: theme.LG}) })
			default:
				ui.ButtonBase().Label(func() string { return kit.Say(top(), under(), locales.CommonEdit()) }).OnClick(func() {
					still()
					shut := func() { still(); a.on.Set(false); done() }
					a.f = newForm(r, id, shut)
					a.f.cancel = shut
					a.on.Set(true)
				}).Group().Style(column, s.Radius(theme.RadiusControl), s.Direction(s.Vertical), s.Pressed(s.Opacity(theme.Dimmed))).Children(func() {
					ui.Row().Style(s.Position(s.Relative), s.MaxWidth(s.Fill)).Children(func() {
						kit.Renamed(kit.Plainly(top))
						// 挂在外面，出来的时候那句话不挪窝。
						ui.Text(locales.CommonEdit).Style(theme.Note, theme.OneLine, s.TextColor(theme.Link), s.Position(s.Absolute), s.Left(s.Fill), s.MarginLeft(theme.SM),
							s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)), ui.Animate(&ui.Transition{Animation: theme.Fade, Opacity: true})).AccessHidden(true)
					})
					said()
				})
			}
		})
		switch {
		case was.Backed:
			kit.Plainly(locales.OneThingChangedBack)
		case was.Back:
			ui.Show(func() bool { return !a.on.Get() }, func() { kit.Button(locales.OneThingChangeBack(), kit.Quiet, back) })
		}
	})
}

// card 是就地改的那张小卡片。键盘在里面时，⌘Return 在哪一格、哪颗按钮上都是存，和填表的小窗口一样。
// 不在里面时归主窗口，是批准眼前那件。
func (f *form) card() {
	el := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.SheetWidth)), kit.Arrive).Role(ui.RoleGroup).Label(locales.CommonEditTitle(f.was.Name)).Children(func() {
		kit.Card(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(theme.MD, theme.MD, 0, theme.MD), s.Gap(theme.MD)).Children(func() {
				f.fields(above, false)
				kit.Refused(f.wrong)
			})
			kit.Foot(func() { f.choices(kit.Button) })
		})
	}).OnShortcut(ui.Cmd, ui.KeyEnter, f.save)
	ui.Watch(el.FocusWithin, func(in, _ bool) { f.r.Amending.Set(in) })
	ui.OnCleanup(func() { f.r.Amending.Set(false) })
	ui.Shortcut(0, ui.KeyEscape, f.cancel)
}
