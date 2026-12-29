package chat

import (
	"cmp"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Stage 是画对话要用到的别处的东西。
type Stage struct {
	Desk    approvals.Desk
	Replies *approvals.Replies
	Board   tasks.Board
	Peek    *files.Peek
	Now     func() time.Time
	// Roster 让起名那一行能就地改，nil 就只写着。
	Roster *whales.Roster
	// Whale 找一头鲸鱼，Visit 切到它。
	Whale func(id int64) whales.Whale
	Visit func(id int64)
	// Held 说你的话还没送到一头鲸鱼那里是在等什么，没在等就空着。绑定里读会跟着变。
	Held func(id int64) string
	// Look 推进来一个任务自己的那一页，nil 就没有入口。
	Look func(task int64)
	// Learn 让鲸鱼记住到这一条为止是怎么做的，以后都照着来，nil 就没有入口。
	Learn func(whale, entry int64)
	// Keep 让鲸鱼记住一件做成了的后台任务是怎么做的，Repeat 把它做成例行任务。nil 就没有入口。
	Keep   func(k tasks.Task)
	Repeat func(k tasks.Task)
	// Chore 打开一条自动化的那一页，nil 就没有入口。
	Chore func(routine int64)
	// Stopped 画一件被停用了的例行任务的卡片，nil 就照普通审批画。
	Stopped func(r approvals.Request, desk approvals.Desk)
	// Connect 画一张带你去打开日历、提醒事项或操作电脑的卡片，nil 就只写一句话。
	Connect func(whale int64, which string)
	// Widen 画说到今天的上限到了那一行上放宽它的那颗按钮，nil 就只写一句话。
	Widen func()
	// Offer 画鲸鱼建议设成自动化的那张卡片，fresh 是你刚定的。
	Offer func(o routines.Offer, fresh bool)
	// Way 画鲸鱼问你一件活以后是不是都这样做的那张卡片。Recall 打开记住的那一篇。
	Way    func(whale int64, o memories.Offer, fresh bool, still func())
	Recall func(whale, memory int64)
	// Due 报告一件要你定的事是不是还在等，Settle 带你去定它。对话里「你不在时」那一行用。
	// Halts 和 SettleTask 是同样的两样，给停在半路等你定的支线。
	Due        func(ask int64) bool
	Settle     func(ask int64)
	Halts      func(task int64) bool
	SettleTask func(task int64)
	// CanPoint 报告底下有没有输入框，能引一段鲸鱼的话接着说。nil 就没有。
	CanPoint func() bool
	// Inset 是内容离两边多远，0 是平常的。
	Inset float32
	// Foot 是输入区有多高，对话给它让出地方。
	Foot *ui.Signal[float32]
	// Found 标出找到的字，没在找就是空的。
	Found *ui.TextHighlight

	from *Stage
}

// Beside 是右栏里的一条对话用的：同样的数据，排得窄一点。底下没有输入区，也不进查找。
func (v *Stage) Beside(inset float32) *Stage {
	return &Stage{Desk: v.Desk, Replies: v.Replies, Board: v.Board, Peek: v.Peek, Now: v.Now, Whale: v.Whale, Visit: v.Visit, Held: v.Held, Stopped: v.Stopped, Connect: v.Connect, Widen: v.Widen, Offer: v.Offer, Way: v.Way, Recall: v.Recall, Due: v.Due, Settle: v.Settle, Halts: v.Halts, SettleTask: v.SettleTask,
		Foot: ui.NewSignal[float32](0), Inset: inset, from: v}
}

// headroom 是对话顶上给工具栏让出的地方，加上内容淡出去的那一截。
const headroom = theme.BarHeight + theme.EdgeFade

// Timeline 画一条对话。top 是工具栏底下还占着多高，查找条开着的时候才有。
func Timeline(t *Thread, v *Stage, top func() float32) {
	if v.CanPoint == nil {
		v.timeline(t, top)
		return
	}
	pick := &kit.Choice{Put: t.Point, Can: v.CanPoint, Foot: v.Foot.Get}
	t.pick = pick
	ui.OnCleanup(func() {
		if t.pick == pick {
			t.pick = nil
		}
	})
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		pick.Beside(func() {
			box := v.timeline(t, top)
			pick.Chosen = func() bool { return !box.Selecting() && len(t.quoted(box)) > 0 }
			pick.Point = func() ([]kit.Pointed, bool) { return t.quoted(box), true }
		})
	})
}

func (v *Stage) timeline(t *Thread, top func() float32) ui.Element {
	var box ui.Element
	box = ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Selectable().CopyData(markdown.CopyData)
	box.ContextMenu(func(m *ui.Menu) { m.EditItems() })
	if v.Found != nil {
		box.HighlightText(v.Found)
	}
	box.Children(func() {
		v.attend(t)
		t.list = ui.List(t.rows, func(l *line) int64 { return l.id }, func(l *line, r ui.ListRow) {
			l.el = r.Element()
			v.row(t, l)
		}).FollowEnd().EstimatedRowHeight(96).Label(locales.ChatLabel)
		t.list.AlwaysBounce()                                                                                 // 话少时也拉得动，和「信息」一样
		t.list.ScrollPadding(func() (float32, float32) { return headroom + top(), v.Foot.Peek() + theme.SM }) // 用键盘走到哪，都不藏在栏底下
		ui.Effect(func() { t.list.ScrollbarInsets(s.Pad(theme.BarHeight+top(), 0, v.Foot.Get(), 0)) })        // 轨道在工具栏下面起，输入区上面止
		t.list.Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Dynamic(func() s.Attr {
			return s.Padding(headroom+top(), v.inset(), v.Foot.Get()+theme.LG, v.inset())
		}))
	})
	v.verify(t)
	t.restore()
	t.say = ui.Current().Announce
	list := t.list
	ui.OnCleanup(func() {
		if t.list == list { // 同一条对话重画时，新的先画上，旧的才收
			t.list, t.say = nil, nil
		}
	})

	ui.AfterFrame(func() {
		first, last := t.list.Visible()
		if first == last {
			return // 还没排过版
		}
		if t.nudge != 0 { // 行放好以后，补上那一条自己滚掉的一截
			t.list.ScrollBy(t.nudge)
			t.nudge = 0
			return
		}
		end := t.list.AtEnd()
		if first < near && !t.whole && !end {
			t.older()
		}
		if t.News.Peek() > 0 && end {
			t.News.Set(0)
		}
		if l := t.seek; l != nil && ui.Untrack(l.mark.Count) > 0 {
			l.seeking.Set(false)
		}
		t.at = Spot{}
		if ls := t.lines.Peek(); !end && first < len(ls) {
			t.at = Spot{ls[first].id, t.list.Bounds().Y + headroom + ui.Untrack(top) - ls[first].el.Bounds().Y}
		}
	})
	return box
}

func (v *Stage) inset() float32 { return cmp.Or(v.Inset, theme.LG) }

// still 让对话停在原处：接下来有东西展开或收起，点的那一行留在鼠标底下，不跟着底部走。
func (t *Thread) still() {
	if t.list != nil {
		t.list.HoldStill(theme.Settle)
	}
}

// Place 是这会儿停在哪，在底部就是零值。
func (t *Thread) Place() Spot { return t.at }

// Restore 让对话打开时停在上次的地方。
func (t *Thread) Restore(at Spot) { t.at = at }

func (t *Thread) restore() {
	if t.at.Entry == 0 || !t.fetch(t.at.Entry) {
		return
	}
	t.list.ScrollTo(slices.Index(t.lines.Peek(), t.byID[t.at.Entry]), s.Start)
	t.nudge = t.at.Offset
}

func side(k Kind) int {
	switch k {
	case User:
		return 1
	case Notice:
		return 2
	}
	return 0
}

// carded 是画成一张卡片的那几种。
func carded(k Kind) bool {
	return k == Approval || k == Question || k == Offer || k == Way || k == Task || k == File
}

// row 是一行：上面留多少白由和前一条的关系定。一句话和它带出来的卡片贴得最近，
// 同一边的近一点，换人说话拉开。
func (v *Stage) row(t *Thread, l *line) {
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column)), s.Dynamic(func() s.Attr {
			prev := l.prev.Get()
			gap := theme.LG
			switch {
			case prev == nil || !v.leftAt(t, l) && apart(prev, l):
				gap = 0
			case prev.kind == Whale && carded(l.kind):
				gap = theme.SM
			case side(prev.kind) == side(l.kind):
				gap = theme.MD
			}
			return s.PaddingTop(gap)
		})).Children(func() {
			ui.Show(func() bool { return v.leftAt(t, l) }, func() { v.whileAway(t, l) })
			ui.Show(func() bool { return apart(l.prev.Get(), l) }, func() { v.dateline(l) })
			v.entry(t, l)
		}).HighlightText(l.mark)
	})
}

func (v *Stage) dateline(l *line) {
	at := l.entry.Peek().At
	above := theme.LG
	if v.from != nil && l.prev.Peek() == nil { // 右栏里的一页，头底下已经淡出去一截了
		above = theme.XS
	}
	ui.Row().Style(s.Justify(s.Center), s.Padding(above, 0, theme.LG, 0)).Children(func() {
		ui.Text(kit.DayTime(at, v.Now())).Style(theme.Note, theme.Figures).Unselectable()
	})
}

func (v *Stage) entry(t *Thread, l *line) {
	switch l.kind {
	case tail:
		v.ending(t)
	case User:
		v.yours(t, l)
	case Whale:
		v.theirs(t, l)
	case Progress:
		v.progress(t, l)
	case Task:
		id := l.entry.Peek().Task
		task := kit.Follow(v.Board.Watch, func() tasks.Task { k, _ := v.Board.Task(id); return k })
		ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
			ui.Show(func() bool { return l.text.Get() != "" }, func() { ui.Text(l.text).Style(theme.Note) })
			tasks.Line(task.Get, v.Board, v.Look)
			v.asksOf(t, task.Get)
		})
	default:
		box := ui.Column().Style(s.Width(s.Fill))
		if l.kind == Approval || l.kind == Question || l.kind == Offer || l.kind == Way {
			// 决定以后卡片收成一行，底下的跟着上来，看得出是哪张收的。
			box.Style(ui.Animate(&ui.Transition{Animation: theme.Slide, Height: true}), s.Overflow(s.Clip))
		}
		box.Children(func() {
			ui.DynamicOn(l.rev.Get, func(int) {
				e, fresh := l.entry.Peek(), l.fresh
				l.fresh = false
				switch l.kind {
				case Tool:
					ui.DynamicOn(func() string { // 接着上一步在写的，也在这一行说
						if !t.drafts(l) {
							return ""
						}
						return t.drafting.Get().Doing()
					}, func(making string) {
						a := *e.Activity
						if making != "" {
							a.Running, a.Steps = true, append(slices.Clone(a.Steps), t.drafting.Peek())
						}
						v.activity(t, l, a)
					})
				case Approval:
					if r := e.Request; r.PutOff() {
						approvals.AwayCard(r.ID, r.Title, r.Later, v.Now(), v.Desk)
						return
					}
					if v.Stopped != nil && e.Request.Stopped != nil && e.Request.Verdict == approvals.Pending {
						v.Stopped(*e.Request, v.Desk)
						return
					}
					approvals.RequestCard(*e.Request, v.Desk, v.Peek, fresh, t.still)
				case Question:
					if q := e.Question; q.PutOff() {
						approvals.AwayCard(q.ID, q.Ask, q.Later, v.Now(), v.Desk)
						return
					}
					approvals.QuestionCard(*e.Question, v.Replies, fresh)
				case Offer:
					v.Offer(*e.Offer, fresh)
				case Way:
					v.Way(t.Whale, *e.Way, fresh, t.still)
				case Handoff:
					v.handoff(t.Whale, *e.Handover)
				case Trial:
					v.tried(e)
				case File:
					ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
						if e.Text != "" {
							ui.Text(e.Text).Style(theme.Body, theme.Passage)
						}
						v.handed(t, e.Files)
					})
				case Notice:
					if e.Matter != nil && v.Roster != nil {
						id := l.id
						v.Roster.MatterLine(t.Whale, *e.Matter, func() bool { return t.lastNamed(id) }, l.named, t.still, t.Focus, func() {
							kit.Tell(locales.OneThingNotChangedBack(), t.src.ChangeBack(t.Whale, id))
						})
						return
					}
					if e.Connect != "" && v.Connect != nil {
						v.Connect(t.Whale, e.Connect)
						return
					}
					switch e.Notice {
					case NoticeReminder:
						kit.Event{Icon: kit.Reminder, Top: e.Text, Under: e.Detail}.Line()
						return
					case NoticeMemory:
						v.kept(t, e)
						return
					}
					v.notice(t, e)
				}
			})
		})
	}
}

// menu 是一条消息的右键菜单：编辑那几样，拷贝整条，以后都照这样做。
func (v *Stage) menu(t *Thread, l *line) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		m.EditItems()
		if t.pick != nil && t.pick.Ready() && t.pick.Can() {
			m.Item(locales.PointHere()).Icon(kit.MenuIcon(kit.SymPoint)).OnClick(t.pick.Do)
		}
		if text := l.text.Peek(); text != "" {
			m.Item(locales.ChatCopy()).Icon(kit.MenuIcon(kit.SymCopy)).OnClick(func() { ui.Current().WriteClipboard(text) })
		}
		if v.Learn != nil && (l.kind == User || l.kind == Whale) {
			m.Item(locales.SkillsAlways()).Icon(kit.MenuIcon(kit.Memory)).OnClick(func() { v.Learn(t.Whale, l.id) })
		}
	}
}

// yours 是你的话：附件在上，话在一个浅灰的泡里，靠右。
// bubble 是你说的话的样子。转发来的你的原话也是这样。
var bubble = s.Of(theme.Body, theme.Passage, s.Background(theme.Fill), s.Radius(theme.RadiusPanel), s.Padding(theme.RowInset, theme.MD), s.MaxWidth(s.Percent(theme.BubbleShare)))

// quiet 是一行旁白的字。
var quiet = s.Of(theme.Body, s.TextColor(theme.Secondary))

func (v *Stage) yours(t *Thread, l *line) {
	e := l.entry.Peek()
	ui.Column().Style(s.Width(s.Fill), s.Align(s.End), s.Gap(theme.SM)).Children(func() {
		if len(e.Attachments) > 0 {
			v.attached(t, e.Attachments)
		}
		if len(e.Points) > 0 {
			v.pointed(t, e.Points)
		}
		if e.Text != "" {
			ui.Text(l.text).Style(bubble).ContextMenu(v.menu(t, l))
		}
		ui.DynamicOn(func() Delivery { return l.entry.Get().Delivery }, func(d Delivery) {
			switch d {
			case Unsent:
				ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
					kit.Plainly(locales.ChatUnsent)
					kit.Button(locales.CommonTryAgain(), kit.Quiet, func() { kit.Tell(locales.ChatUnsent(), t.src.Retry(t.Whale, l.id)) })
				}).Role(ui.RoleStatus)
			case Sending:
				v.sending(t, l)
			case Sent:
				// 只有最后一句写「已送达」，旧的不用一直挂着。
				ui.Show(func() bool { return t.lastYours() == l && v.fresh(l) }, func() {
					ui.Text(locales.ChatSent).Style(theme.Note)
				})
			}
		})
	})
}

// sending 是还没送到的一句底下那行。知道在等什么就说在等什么，前面转着，不像是卡住了。只有最后一句说。
func (v *Stage) sending(t *Thread, l *line) {
	why := func() string {
		if v.Held == nil || t.lastYours() != l {
			return ""
		}
		return v.Held(t.Whale)
	}
	ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center)).Role(ui.RoleStatus).Children(func() {
		ui.Show(func() bool { return why() != "" }, func() { kit.Busy(theme.SpinSmall) })
		ui.Text(func() string { return cmp.Or(why(), locales.ChatSending()) }).Style(theme.Note)
	})
}

// fresh 报告一句话是不是刚说的。
func (v *Stage) fresh(l *line) bool { return v.Now().Sub(l.entry.Peek().At) < 2*time.Minute }

// lastYours 是对话里你最近的一句。它后面已经有回复就不算。
func (t *Thread) lastYours() *line {
	ls := t.lines.Get()
	if n := len(ls); n > 0 && ls[n-1].kind == User {
		return ls[n-1]
	}
	return nil
}

// fileChip 是随话带的一个文件，发之前和发之后一个样子：图标、名字、多大。点一下就地看。文件夹是文件夹的图标，没有多大。
func fileChip(p *files.Spot, a Attachment, all func() []files.File) ui.Element {
	icon := kit.FileIcon(p.Name)
	if a.Folder {
		icon = kit.SymFolder
	}
	return p.Handle(ui.ButtonBase(), all).Style(s.Pressed(s.Background(theme.Held)), chipped()).Children(func() {
		badge(func() { p.Icon(icon) })
		kit.Two(func() { p.Title() }, func() {
			ui.Show(func() bool { return !a.Folder || p.Missing() }, func() {
				ui.Text(func() string {
					if p.Missing() {
						return locales.CommonGone()
					}
					return kit.Bytes(a.Size)
				}).Style(theme.Note, theme.Figures, theme.OneLine)
			})
		})
	})
}

// chipped 是随话带的一个文件那块底，小面板里的也是。
func chipped() s.Attr {
	return s.Of(s.Justify(s.Start), s.Gap(theme.SM), s.Align(s.Center), s.Height(theme.Pt(theme.TrayThumb)), s.Padding(0, theme.MD), s.Radius(theme.RadiusRow), s.Background(theme.Group), s.MaxWidth(theme.ChipWidth))
}

// badge 是那一块最前面的图标，在一格里居中，字从哪起都一样，和卡片里的行一个规矩。
// 图标宽窄不一，换一版系统同一个图标也会宽一点窄一点，不占定好的一格，后面的都跟着挪。
func badge(icon func()) {
	ui.Box().Style(s.Width(theme.Pt(theme.LeadBox)), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(icon)
}

// theirs 是鲸鱼的话。不装框，直接写在底上，读着像文章。还没写出字时是「在想」。
func (v *Stage) theirs(t *Thread, l *line) {
	ui.Show(func() bool { return !l.done.Get() && l.text.Get() == "" }, func() {
		row := v.busy(t, func() bool { return !t.led(l) }, locales.ChatThinking)
		if !l.took { // 末尾那一行刚才就写着「在想」，换成这一条不用再出来一次
			row.Style(kit.Arrive)
		}
	}, func() {
		ui.Box().Style(s.Width(s.Fill)).Children(func() {
			markdown.Stream(l.text, l.done, v.options(t)).Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Prose)))
		}).ContextMenu(v.menu(t, l))
	})
}

// progress 是任务报的一句进度，和工具活动那一行一样灰。最近那句是活的，前面转着。
func (v *Stage) progress(t *Thread, l *line) {
	ui.DynamicOn(func() bool { return t.leading() == l }, func(live bool) {
		row := ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.MaxWidth(theme.Pt(theme.Prose)))
		row.Children(func() {
			if live {
				kit.Busy(theme.SpinSmall)
			}
			ui.Text(l.text).Style(theme.Body, s.TextColor(theme.Secondary), s.MinWidth(0))
		})
		if live {
			row.Role(ui.RoleStatus).Label(l.text.Get)
		}
	})
}

// aside 是对话里不装框的一行：左边和正文对齐，悬停才看得到能点的那一块。
func aside(b ui.Element) ui.Element {
	return b.Style(s.Gap(theme.SM), s.Height(theme.Pt(theme.HeightRegular)), s.Padding(0, theme.SM), s.Margin(0, 0, 0, -theme.SM), s.Radius(theme.RadiusControl), s.AlignSelf(s.Start), s.MaxWidth(s.Fill),
		s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Held)))
}

// activity 是一串工具动作。默认一行说清做了什么，点开看每一步。
func (v *Stage) activity(t *Thread, l *line, a Activity) {
	head := aside(ui.ButtonBase().Expanded(l.open).Label(func() string { return summary(a) }).OnClick(func() { t.still(); l.open.Set(!l.open.Peek()) }))
	head.Children(func() {
		if a.Running { // 做完了的前面什么都没有，没成的由那句话说
			ui.Show(func() bool { return !t.led(l) }, func() { kit.Busy(theme.SpinSmall) })
		}
		ui.Text(summary(a)).Style(theme.Body, theme.OneLine, s.TextColor(theme.Secondary))
		kit.Chevron(l.open.Get)
	})
	kit.Reveal(l.open.Get, func() {
		ui.Column().Style(s.Margin(theme.XS, 0, theme.XS, theme.MD), s.Gap(theme.SM)).Children(func() {
			for _, st := range a.Steps {
				v.step(t.Whale, st)
			}
		})
	})
}

func (v *Stage) step(whale int64, st Step) {
	ui.Column().Style(s.Gap(theme.Hair), s.Width(s.Fill)).Children(func() {
		verb, object := st.Said()
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Baseline)).Children(func() {
			ui.Text(verb).Style(theme.Body, s.TextColor(theme.Secondary), s.Shrink(0))
			as := theme.Body
			if st.as(DeedRun) { // 命令本身照代码排
				as = theme.Code
			}
			if len(st.Files) > 0 {
				v.papers(whale, st)
			} else {
				ui.Text(object).Style(as, theme.OneLine, s.Grow(1), s.MinWidth(0))
			}
			if st.Failed {
				kit.Plainly(locales.StepFailedMark()).Style(s.Shrink(0))
			}
			if st.Took > 0 {
				ui.Text(took(st.Took)).Style(theme.Note, theme.Figures, s.Shrink(0))
			}
		})
		if out := st.output(); out != "" {
			ui.Text(out).Style(theme.Code, s.TextColor(theme.Secondary), s.MaxLines(8))
		}
	})
}

// papers 是一步读写的几个文件，只写名字。盘上有的能点，就地看，左右翻的是这一步里的。
// 没有的只是几个字：没写成，后来删了，都不在这里分辨。
func (v *Stage) papers(whale int64, st Step) {
	var all []files.File
	for _, path := range st.Files {
		all = append(all, files.At(path).By(whale))
	}
	ui.Row().Style(s.GapX(theme.SM), s.Wrap(true), s.Align(s.Baseline), s.Grow(1), s.MinWidth(0)).Children(func() {
		if before := st.before(); before != "" {
			ui.Text(before).Style(theme.Body, s.Shrink(0))
		}
		for _, f := range all {
			p := v.Peek.Spot(f)
			ui.Show(func() bool { return p.Now().Here }, func() {
				p.Handle(ui.ButtonBase(), func() []files.File { return all }).Style(s.MinWidth(0), s.MaxWidth(s.Fill), s.Radius(theme.RadiusControl), s.Pressed(s.Opacity(theme.Dimmed))).Children(func() {
					ui.Text(f.Name).Style(theme.Body, theme.OneLine, s.MinWidth(0), s.TextColor(theme.Link)).TruncateMiddle()
				})
			}, func() {
				ui.Text(f.Name).Style(theme.Body, theme.OneLine, s.MinWidth(0)).TruncateMiddle()
			})
		}
	})
}

// handoff 是鲸鱼之间的交接，一行说清谁把什么交给了谁，点一下去看那头。
func (v *Stage) handoff(here int64, h Handover) {
	from, to := v.Whale(h.From), v.Whale(h.To)
	from.Name, to.Name = cmp.Or(from.Name, h.FromName), cmp.Or(to.Name, h.ToName) // 后来删了的也叫得出名字
	if h.Forward {
		v.forwarded(here, h, from, to)
		return
	}
	icon, before, after, other, label := kit.HandOut, locales.HandoffTo(), "", to, locales.HandoffLabel
	if h.To == here {
		icon, before, after, other = kit.HandIn, "", locales.HandoffFrom(), from
	}
	if h.Back {
		after, label = locales.HandoffBack(), locales.HandoffLabelBack
	}
	if h.What == "" || !h.Back && h.Status == HandoverFailed {
		h.What = strings.TrimSpace(locales.HandoffFailed(h.What, h.Reason))
	}
	aside(ui.ButtonBase().Label(label(from.Name, to.Name, h.What)).OnClick(func() { v.Visit(other.ID) })).Children(func() {
		kit.Icon(icon, theme.IconRow, theme.Secondary)
		if before != "" {
			ui.Text(before).Style(quiet, s.Shrink(0))
		}
		whales.Still(other.Look, other.Name, func() whales.State { return whales.Idle }, theme.FaceText)
		if after == "" {
			ui.Text(locales.HandoffLead(other.Name)).Style(quiet, s.Shrink(0))
		} else {
			ui.Text(other.Name).Style(quiet, s.Shrink(0))
			ui.Text(locales.HandoffLead(after)).Style(quiet, s.Shrink(0))
		}
		ui.Text(h.What).Style(quiet, theme.OneLine)
		kit.Arrow()
	})
}

// tried 是试了一次自动化，一行说清什么都没改，点一下去看它本来会做什么。
func (v *Stage) tried(e Entry) {
	body := func() {
		if e.Trial.Now {
			kit.Busy(theme.SpinSmall)
		} else {
			kit.Icon(kit.Routine, theme.IconRow, theme.Secondary)
		}
		ui.Text(e.Text).Style(quiet, theme.OneLine)
	}
	if v.Chore == nil {
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center)).Children(body)
		return
	}
	aside(ui.ButtonBase().Label(e.Text).OnClick(func() { v.Chore(e.Trial.Routine) })).Children(func() {
		body()
		kit.Arrow()
	})
}

// forwarded 是转发：说的那头在鲸鱼那句话底下一行，写转发到了哪头。你的话就在上面，不再写一遍。
// 转去的那头一行写从哪头转发来，底下是你的原话，和你在这里说的一样。两行都点了去另一头。
// 没转发成的没有这一行，鲸鱼自己说为什么。
// 新鲸鱼开工的那段开头也走这里：提议的那头写「已交给」，新的那头写是谁替你写的开头，底下是那头鲸鱼的话，不画成你的。
func (v *Stage) forwarded(here int64, h Handover, from, to whales.Whale) {
	icon, other, say, label := kit.HandOut, to, locales.ForwardTo, locales.ForwardTo(to.Name)
	switch {
	case h.Opening && h.To == here:
		icon, other, say, label = kit.HandIn, from, locales.OpeningFrom, locales.OpeningFromLabel(from.Name, h.What)
	case h.Opening:
		say, label = locales.OpeningTo, locales.OpeningTo(to.Name)
	case h.To == here:
		icon, other, say, label = kit.HandIn, from, locales.ForwardFrom, locales.ForwardFromLabel(from.Name, h.What)
	}
	before, after := around(say)
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
		aside(ui.ButtonBase().Label(label).OnClick(func() { v.Visit(other.ID) })).Children(func() {
			kit.Icon(icon, theme.IconRow, theme.Secondary)
			if before != "" {
				ui.Text(before).Style(quiet, s.Shrink(0))
			}
			whales.Still(other.Look, other.Name, func() whales.State { return whales.Idle }, theme.FaceText)
			ui.Text(other.Name).Style(quiet, theme.OneLine)
			if after != "" {
				ui.Text(after).Style(quiet, s.Shrink(0))
			}
			kit.Arrow()
		})
		switch {
		case h.To == here && h.Opening:
			ui.Text(h.What).Style(theme.Body, s.TextColor(theme.Secondary), s.Width(s.Fill)).Selectable()
		case h.To == here:
			ui.Column().Style(s.Width(s.Fill), s.Align(s.End)).Children(func() {
				ui.Text(h.What).Style(bubble).Selectable()
			})
		}
	})
}

// around 把一句带名字的话在名字处分成前后两半，名字前面好放头像。整句在 locales 里，
// 语序由每种语言自己定。
func around(say func(name string) string) (before, after string) {
	const mark = "\x00"
	before, after, _ = strings.Cut(say(mark), mark)
	return strings.TrimSpace(before), strings.TrimSpace(after)
}

// notice 是应用自己说的话，居中，不和对话混在一起。没成、停了、断了网都照实写，不带图标。
// 只有批准了却没做、没同意就做了的那一句前面是红的，等你接着说过话，它就退成和别的一样。
func (v *Stage) notice(t *Thread, e Entry) {
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(theme.Hair)).Role(ui.RoleStatus).Children(func() {
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.Justify(s.Center), s.Wrap(true), s.MaxWidth(s.Fill)).Children(func() {
			ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				if e.Notice == NoticeAlarm {
					ui.Show(func() bool { return t.alarming(e.ID) }, func() { kit.Warn("alarm " + strconv.FormatInt(e.ID, 10)) })
				}
				kit.Plainly(e.Text)
			})
			if e.Undo {
				kit.Button(locales.CommonUndo(), kit.Quiet, func() { kit.Tell(locales.ChatNotUndone(), t.src.Undo(t.Whale, e.ID)) })
			}
			if e.Widen && v.Widen != nil {
				v.Widen()
			}
			if e.Cut {
				ui.Show(func() bool { return t.last(e.ID) }, func() {
					kit.Button(locales.ChatContinue(), kit.Quiet, func() { kit.Tell(locales.ChatUnsent(), t.src.Send(t.Whale, Draft{Text: locales.ChatContinue()})) })
				})
			}
		})
		if e.Detail != "" {
			kit.Plainly(e.Detail)
		}
	})
}

// kept 是记忆里的一处改动，和提醒是同一种行：记住了什么，底下是引的原话。一件活怎么做的整行能点，
// 推进来那一篇。还能撤销的行尾一颗小按钮，撤销过的整行灰下去，按钮的地方写「已撤销」。
func (v *Stage) kept(t *Thread, e Entry) {
	ev := kit.Event{Icon: kit.Memory, Top: e.Text, Under: e.Detail}
	if e.Recalls != 0 && v.Recall != nil {
		ev.Open = func() { v.Recall(t.Whale, e.Recalls) }
	}
	if e.Undo {
		ev.Act, ev.Do = locales.CommonUndo(), func() { kit.Tell(locales.ChatNotUndone(), t.src.Undo(t.Whale, e.ID)) }
	} else {
		ev.Done = locales.CommonUndone()
	}
	ev.Line()
}

// alarming 报告一条警报是不是还没人理：它是最后一条，后面你也还没说过话。
func (t *Thread) alarming(id int64) bool {
	for _, l := range slices.Backward(t.lines.Get()) {
		switch {
		case l.id == id:
			return true
		case l.kind == User, l.kind == Notice && l.entry.Peek().Notice == NoticeAlarm:
			return false
		}
	}
	return false
}

// asksOf 是一条支线在等你批准、回答的事，摆在对话里它那一行底下，和「需要你的」里是同样的卡片，在这里就能定，
// 不用进它那一页。定了就收走，经过里留着那一张。推迟了的收成一行，写什么时候再提醒你。
func (v *Stage) asksOf(t *Thread, task func() tasks.Task) {
	type ask struct {
		id       int64
		question bool
	}
	all := ui.NewMemoFunc(func() []ask {
		var out []ask
		k := task()
		for _, r := range k.Requests {
			if r.Verdict == approvals.Pending {
				out = append(out, ask{r.ID, false})
			}
		}
		for _, q := range k.Questions {
			if !q.Answered() && !q.Lapsed {
				out = append(out, ask{q.ID, true})
			}
		}
		return out
	}, slices.Equal)
	ui.For(all, func(a ask) ask { return a }, func(a ask) {
		if a.question {
			ui.DynamicOnFunc(func() approvals.Question {
				k := task()
				if i := slices.IndexFunc(k.Questions, func(q approvals.Question) bool { return q.ID == a.id }); i >= 0 {
					return k.Questions[i]
				}
				return approvals.Question{}
			}, func(q approvals.Question) {
				switch {
				case q.ID == 0:
				case q.PutOff():
					approvals.AwayCard(q.ID, q.Ask, q.Later, v.Now(), v.Desk)
				default:
					approvals.QuestionCard(q, v.Replies, false)
				}
			}, func(a, b approvals.Question) bool { return reflect.DeepEqual(a, b) })
			return
		}
		ui.DynamicOnFunc(func() approvals.Request {
			k := task()
			if i := slices.IndexFunc(k.Requests, func(r approvals.Request) bool { return r.ID == a.id }); i >= 0 {
				return k.Requests[i]
			}
			return approvals.Request{}
		}, func(r approvals.Request) {
			switch {
			case r.ID == 0:
			case r.PutOff():
				approvals.AwayCard(r.ID, r.Title, r.Later, v.Now(), v.Desk)
			default:
				approvals.RequestCard(r, v.Desk, v.Peek, false, t.still)
			}
		}, func(a, b approvals.Request) bool { return reflect.DeepEqual(a, b) })
	})
}
