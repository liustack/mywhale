package chat

import (
	"bytes"
	"cmp"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// Stage 是画对话要用到的别处的东西。
type Stage struct {
	Desk    approvals.Desk
	Replies *approvals.Replies
	Board   tasks.Board
	Shelf   artifacts.Shelf
	Peek    *artifacts.Peek
	Now     func() time.Time
	// Whale 找一头鲸鱼，Visit 切到它。
	Whale func(id int64) whales.Whale
	Visit func(id int64)
	// Look 打开一件长活里的对话，nil 就没有入口。
	Look func(task int64)
	// Asides 是消息下面的串，串自己里面没有。
	Asides *Asides
	// Learn 把到这一条为止的做法存成技能，nil 就没有入口。
	Learn func(t *Thread, entry int64)
	// Keep 把一件做成了的长活的做法存成技能，card 是它的卡片。Repeat 把它做成例行任务。nil 就没有入口。
	Keep   func(t *Thread, card int64, k tasks.Task)
	Repeat func(k tasks.Task)
	// Draft 画一份技能草稿的卡片，nil 就照普通审批画。
	Draft func(r approvals.Request, desk approvals.Desk, still func())
	// Inset 是内容离两边多远，0 是平常的。Paper 是底色，nil 是对话的那张纸。
	Inset float32
	Paper func() s.Color
	// Foot 是输入区有多高，对话给它让出地方。
	Foot *ui.Signal[float32]
	// Found 标出找到的字，没在找就是空的。
	Found *ui.TextHighlight

	md   markdown.Options
	from *Stage
}

// Beside 是右栏里的一条对话用的：同样的数据，排得窄一点。不能再开串，也不进查找。
func (v *Stage) Beside(foot, inset float32, paper func() s.Color) *Stage {
	return &Stage{Desk: v.Desk, Replies: v.Replies, Board: v.Board, Shelf: v.Shelf, Peek: v.Peek, Now: v.Now, Whale: v.Whale, Visit: v.Visit, Draft: v.Draft,
		Foot: ui.NewSignal(foot), Inset: inset, Paper: paper, from: v}
}

// Options 是鲸鱼的话怎么排，全部对话共用一份。
func (v *Stage) options() *markdown.Options {
	if v.from != nil {
		return v.from.options()
	}
	if v.md.Theme == nil {
		v.md = markdown.Options{PreserveLineBreaks: true, ShareSelection: true, Theme: theme.Markdown()}
	}
	return &v.md
}

// headroom 是对话顶上给工具栏让出的地方，加上内容淡出去的那一截。
const headroom = theme.BarHeight + theme.EdgeFade

// Timeline 画一条对话。top 是工具栏底下还占着多高，查找条开着的时候才有。
func Timeline(t *Thread, v *Stage, top func() float32) {
	var box ui.Element
	box = ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Selectable().CopyData(markdown.CopyData)
	box.ContextMenu(func(m *ui.Menu) { m.EditItems() })
	if v.Found != nil {
		box.HighlightText(v.Found)
	}
	box.Children(func() {
		t.list = ui.List(t.lines, func(l *line) int64 { return l.id }, func(l *line, r ui.ListRow) {
			l.el = r.Element()
			v.row(t, l)
		}).FollowEnd().EstimatedRowHeight(96).Label("对话")
		t.list.AlwaysBounce()                                                                                 // 话少时也拉得动，和「信息」一样
		t.list.ScrollPadding(func() (float32, float32) { return headroom + top(), v.Foot.Peek() + theme.SM }) // 用键盘走到哪，都不藏在栏底下
		t.list.Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Dynamic(func() s.Attr {
			return s.Padding(headroom+top(), v.inset(), v.Foot.Get()+theme.LG, v.inset())
		}))
	})
	t.restore()
	t.say = ui.Current().Announce
	ui.OnCleanup(func() { t.list, t.say = nil, nil })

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
		t.at = Spot{}
		if ls := t.lines.Peek(); !end && first < len(ls) {
			t.at = Spot{ls[first].id, t.list.Bounds().Y + headroom + ui.Untrack(top) - ls[first].el.Bounds().Y}
		}
	})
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
func carded(k Kind) bool { return k == Approval || k == Question || k == Task || k == File }

// row 是一行：上面留多少白由和前一条的关系定。一句话和它带出来的卡片贴得最近，
// 同一边的近一点，换人说话拉开。
func (v *Stage) row(t *Thread, l *line) {
	shown := func() bool { return true }
	if l.kind == File {
		l.files = v.unproven(t, l)
		shown = func() bool { return len(l.files.Get()) > 0 || l.entry.Peek().Text != "" }
	}
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		ui.Column().Group().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column)), s.Dynamic(func() s.Attr {
			prev := l.prev.Get()
			gap := theme.LG
			switch {
			case prev == nil || !shown() || apart(prev, l):
				gap = 0
			case prev.kind == Whale && carded(l.kind):
				gap = theme.SM
			case side(prev.kind) == side(l.kind):
				gap = theme.MD
			}
			return s.PaddingTop(gap)
		})).Children(func() {
			ui.Show(func() bool { return apart(l.prev.Get(), l) }, func() { v.dateline(l) })
			if t.Root == l.id {
				v.root(t, l)
				return
			}
			ui.Show(shown, func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
					v.entry(t, l)
					v.under(t, l)
				})
			})
		})
	})
}

// unproven 是一条里还要单独给卡的文件。旁边那件长活的证据里已经列着的，就不再说一遍。
// 核对过的长活收成一行，看不见证据，文件还是要给。
func (v *Stage) unproven(t *Thread, l *line) *ui.Signal[[]artifacts.File] {
	return kit.Follow(v.Board.Watch, func() []artifacts.File {
		ts := v.Board.Tasks(t.Whale)
		return slices.DeleteFunc(slices.Clone(l.entry.Peek().Files), func(f artifacts.File) bool {
			return slices.ContainsFunc(ts, func(k tasks.Task) bool {
				return k.Phase != tasks.Verified && slices.ContainsFunc(k.Evidence, func(e tasks.Evidence) bool {
					return e.Kind == "file" && filepath.Base(e.Title) == f.Name
				})
			})
		})
	})
}

func (v *Stage) dateline(l *line) {
	at := l.entry.Peek().At
	above := theme.LG
	if v.from != nil && l.prev.Peek() == nil { // 右栏里的一页，头底下已经淡出去一截了
		above = theme.XS
	}
	ui.Row().Style(s.Justify(s.Center), s.Padding(above, 0, theme.LG, 0)).Children(func() {
		ui.Text(kit.Day(at, v.Now())+" "+kit.Clock(at)).Style(theme.Note, theme.Figures).Unselectable()
	})
}

// hands 是一张长活卡片要用到的。
func (v *Stage) hands(t *Thread, l *line) tasks.Hands {
	h := tasks.Hands{Board: v.Board, Desk: v.Desk, Replies: v.Replies, Now: v.Now, Look: v.Look, Say: t.Tell, Give: t.Fill, Repeat: v.Repeat}
	if v.Keep != nil {
		h.Keep = func(k tasks.Task) { v.Keep(t, l.id, k) }
	}
	return h
}

func (v *Stage) entry(t *Thread, l *line) {
	switch l.kind {
	case User:
		v.yours(t, l)
	case Whale:
		v.theirs(t, l)
	case Task:
		id := l.entry.Peek().Task
		task := kit.Follow(v.Board.Watch, func() tasks.Task { k, _ := v.Board.Task(id); return k })
		ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
			ui.Show(func() bool { return l.text.Get() != "" }, func() { ui.Text(l.text).Style(theme.Note) })
			tasks.Card(task.Get, v.hands(t, l), l.open, t.still)
		})
	default:
		box := ui.Column().Style(s.Width(s.Fill))
		if l.kind == Approval || l.kind == Question {
			// 决定以后卡片收成一行，底下的跟着上来，看得出是哪张收的。
			box.Style(ui.Animate(&ui.Transition{Animation: theme.Slide, Height: true}), s.Overflow(s.Clip))
		}
		box.Children(func() {
			ui.DynamicOn(l.rev.Get, func(int) {
				e, fresh := l.entry.Peek(), l.fresh
				l.fresh = false
				switch l.kind {
				case Tool:
					activity(l, *e.Activity, t.still)
				case Approval:
					if v.Draft != nil && e.Request.Skill != 0 && e.Request.Verdict == approvals.Pending {
						v.Draft(*e.Request, v.Desk, t.still)
						return
					}
					approvals.RequestCard(*e.Request, v.Desk, fresh, t.still)
				case Question:
					approvals.QuestionCard(*e.Question, v.Replies, fresh)
				case Handoff:
					v.handoff(t.Whale, *e.Handover)
				case File:
					ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
						if e.Text != "" {
							ui.Text(e.Text).Style(theme.Body, theme.Passage)
						}
						ui.DynamicOn(func() string { // 旁边的证据变了，要给的也跟着变
							var paths []string
							for _, f := range l.files.Get() {
								paths = append(paths, f.Path)
							}
							return strings.Join(paths, "\n")
						}, func(string) {
							v.files(t, l.files.Peek())
						})
					})
				case Notice:
					notice(t, e)
				}
			})
		})
	}
}

// yours 是你的话：附件在上，话在一个浅灰的泡里，靠右。
func (v *Stage) yours(t *Thread, l *line) {
	e := l.entry.Peek()
	ui.Column().Style(s.Width(s.Fill), s.Align(s.End), s.Gap(theme.SM)).Children(func() {
		if len(e.Attachments) > 0 {
			attached(e.Attachments)
		}
		if e.Text != "" {
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center), s.Justify(s.End)).Children(func() {
				v.branch(l)
				b := ui.Text(l.text).Style(theme.Body, theme.Passage, s.Background(theme.Fill), s.Radius(theme.RadiusPanel),
					s.Padding(theme.BubbleInset, theme.MD), s.MaxWidth(s.Percent(theme.BubbleShare)))
				b.ContextMenu(v.menu(t, l))
			})
		}
		ui.DynamicOn(func() Delivery { return l.entry.Get().Delivery }, func(d Delivery) {
			switch d {
			case Unsent:
				ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
					ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center)).Children(func() {
						kit.Icon("exclamationmark.circle.fill", theme.IconNote, theme.Bad)
						ui.Text("没发出去").Style(theme.Note)
					})
					kit.Button("重试", kit.Quiet, func() { kit.Tell("没发出去", t.src.Retry(t.Whale, l.id)) })
				}).Role(ui.RoleStatus)
			case Sending:
				ui.Text("发送中").Style(theme.Note).Role(ui.RoleStatus)
			case Sent:
				// 只有最后一句写「已送达」，旧的不用一直挂着。
				ui.Show(func() bool { return t.lastYours() == l && v.fresh(l) }, func() {
					ui.Text("已送达").Style(theme.Note)
				})
			}
		})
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

// attached 是随话带的东西：图片一排，文件一排，都靠右。
func attached(as []Attachment) {
	var pics []*ui.Bitmap
	var named, files []Attachment
	for _, a := range as {
		if pic := picture(a.Image); pic != nil {
			pics, named = append(pics, pic), append(named, a)
		} else {
			files = append(files, a)
		}
	}
	row := func(n int, one func(i int)) {
		if n == 0 {
			return
		}
		ui.Row().Style(s.Gap(theme.SM), s.Wrap(true), s.Justify(s.End), s.MaxWidth(s.Percent(theme.BubbleShare))).Children(func() {
			for i := range n {
				one(i)
			}
		})
	}
	row(len(pics), func(i int) {
		w, h := ui.ImageSize(pics[i])
		k := min(theme.Thumb/max(w, h), 1)
		ui.Image(pics[i]).Label(named[i].Name).Style(s.Width(w*k), s.Height(h*k), s.Radius(theme.RadiusCard), s.BorderWidth(theme.Hairline), s.BorderColor(theme.Separator))
	})
	row(len(files), func(i int) { fileChip(files[i].Name, kit.Bytes(files[i].Size)) })
}

func picture(data []byte) *ui.Bitmap {
	if len(data) == 0 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return ui.NewBitmap(img)
}

// FileIcon 是文件的图标，按扩展名。
func FileIcon(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".txt", ".doc", ".docx", ".pages":
		return "doc.text"
	case ".pdf":
		return "doc.richtext"
	case ".csv", ".xlsx", ".numbers":
		return "tablecells"
	case ".png", ".jpg", ".jpeg", ".heic", ".gif":
		return "photo"
	case ".go", ".js", ".ts", ".py", ".swift", ".sh", ".toml", ".json", ".yaml":
		return "chevron.left.forwardslash.chevron.right"
	case ".zip", ".gz", ".dmg":
		return "archivebox"
	}
	return "doc"
}

// fileChip 是随话带的一个文件：图标、名字、多大。
func fileChip(name, detail string) ui.Element {
	return ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.Height(theme.Pt(theme.RowHead)), s.Padding(0, theme.MD), s.Radius(theme.RadiusCard), s.Background(theme.Group), s.MaxWidth(theme.ChipWidth)).Children(func() {
		kit.Icon(FileIcon(name), theme.IconBar, theme.Secondary)
		kit.Two(func() { ui.Text(name).Style(theme.Body, theme.OneLine).TruncateMiddle() }, func() {
			ui.Text(detail).Style(theme.Note, theme.Figures, theme.OneLine)
		})
	})
}

// theirs 是鲸鱼的话。不装框，直接写在底上，读着像文章。还没写出字时是「在想」。
func (v *Stage) theirs(t *Thread, l *line) {
	ui.Show(func() bool { return !l.done.Get() && l.text.Get() == "" }, func() {
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), kit.Arrive).Children(func() {
			ui.DynamicOn(func() bool { return t.Pace.Get() == Stopping }, func(stopping bool) {
				if stopping {
					kit.Winding(theme.IconNote.Size, theme.Secondary)
					ui.Text("正在停").Style(theme.Body, s.TextColor(theme.Secondary))
					return
				}
				kit.Pulse(theme.IconNote.Size, theme.Accent)
				ui.Text("在想").Style(theme.Body, s.TextColor(theme.Secondary))
			})
		}).Role(ui.RoleStatus)
	}, func() {
		ui.Box().Style(s.Width(s.Fill), s.Position(s.Relative)).Children(func() {
			md := markdown.Stream(l.text, l.done, v.options())
			md.Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Prose)))
			ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Right(0)).Children(func() { v.branch(l) })
		}).ContextMenu(v.menu(t, l))
	})
}

// aside 是对话里不装框的一行：左边和正文对齐，悬停才看得到能点的那一块。
func aside(b ui.Element) ui.Element {
	return b.Style(s.Gap(theme.SM), s.Height(theme.Pt(theme.ControlSmall)), s.Padding(0, theme.SM), s.Margin(0, 0, 0, -theme.SM), s.Radius(theme.RadiusControl), s.AlignSelf(s.Start), s.MaxWidth(s.Fill),
		s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Held)))
}

// activity 是一串工具动作。默认一行说清做了什么，点开看每一步。
func activity(l *line, a Activity, still func()) {
	head := aside(ui.ButtonBase().Expanded(l.open).Label(func() string { return summary(a) }).OnClick(func() { still(); l.open.Set(!l.open.Peek()) }))
	head.Children(func() {
		ui.Box().Style(s.Size(theme.IconNote.Size), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(func() {
			switch {
			case a.Running:
				kit.Pulse(theme.IconNote.Size, theme.Accent)
			case failed(a):
				kit.Icon("exclamationmark.circle.fill", theme.IconNote, theme.Bad)
			default:
				kit.Icon("checkmark", theme.IconNote, theme.Tertiary)
			}
		})
		ui.Text(summary(a)).Style(theme.Body, theme.OneLine, s.TextColor(theme.Secondary))
		kit.Chevron(l.open.Get)
	})
	ui.Show(l.open, func() {
		ui.Column().Style(s.Margin(theme.XS, 0, theme.XS, theme.XS), s.Padding(0, 0, 0, theme.MD), s.BorderWidth(0, 0, 0, theme.Line), s.BorderColor(theme.Separator), s.Gap(theme.SM)).Children(func() {
			for _, st := range a.Steps {
				step(st)
			}
		})
	})
}

// ran 是跑了一条命令，对象就是命令本身，照代码排。读的、改的、搜的是名字。
const ran = "运行"

func step(st Step) {
	ui.Column().Style(s.Gap(theme.Hair), s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Baseline)).Children(func() {
			ui.Text(st.Verb).Style(theme.Body, s.TextColor(theme.Secondary), s.Shrink(0))
			as := theme.Body
			if st.Verb == ran {
				as = theme.Code
			}
			ui.Text(st.Object).Style(as, theme.OneLine, s.Grow(1), s.MinWidth(0))
			if st.Took > 0 {
				ui.Text(took(st.Took)).Style(theme.Note, theme.Figures, s.Shrink(0))
			}
		})
		if st.Output != "" {
			ink := theme.Secondary
			if st.Failed {
				ink = theme.Bad
			}
			ui.Text(st.Output).Style(theme.Code, s.TextColor(ink), s.MaxLines(8))
		}
	})
}

func took(d time.Duration) string { return fmt.Sprintf("%.1f 秒", d.Seconds()) }

func failed(a Activity) bool {
	for _, st := range a.Steps {
		if st.Failed {
			return true
		}
	}
	return false
}

// files 是对着一个文件做的那几样。
var files = []string{"读", "改", "写"}

// named 是一步动作的说法。一行里放不下整条路径，文件只说名字，展开了有全的。
func named(st Step) string {
	if slices.Contains(files, st.Verb) && filepath.IsAbs(st.Object) {
		st.Object = filepath.Base(st.Object)
	}
	return strings.TrimSpace(st.Verb + " " + st.Object)
}

// summary 把一串动作说成一句话。还在做的时候说正在做的那一步。
func summary(a Activity) string {
	if n := len(a.Steps); a.Running && n > 0 {
		return "正在" + named(a.Steps[n-1])
	}
	// 没成的不算做了，单说。同一个文件读几遍还是一个文件。
	var order []string
	done, missed := map[string][]string{}, []Step{}
	for _, st := range a.Steps {
		if st.Failed {
			missed = append(missed, st)
			continue
		}
		if done[st.Verb] == nil {
			order = append(order, st.Verb)
		}
		done[st.Verb] = append(done[st.Verb], st.Object)
	}
	var parts []string
	for _, v := range order {
		all := done[v]
		n, unit := len(all), "次"
		switch {
		case slices.Contains(files, v):
			slices.Sort(all)
			n, unit = len(slices.Compact(all)), "个文件"
		case v == ran:
			unit = "条命令"
		}
		if utf8.RuneCountInString(v) <= 2 { // 「交出文件」这样带着东西的，后面接不了「了」
			v += "了"
		}
		parts = append(parts, fmt.Sprintf("%s %d %s", v, n, unit))
	}
	switch len(missed) {
	case 0:
	case 1:
		parts = append(parts, named(missed[0])+" 没成")
	default:
		parts = append(parts, fmt.Sprintf("有 %d 步没成", len(missed)))
	}
	return strings.Join(parts, "，")
}

// handoff 是鲸鱼之间的交接，一行说清谁把什么交给了谁，点一下去看那头。
func (v *Stage) handoff(here int64, h Handover) {
	from, to := v.Whale(h.From), v.Whale(h.To)
	from.Name, to.Name = cmp.Or(from.Name, h.FromName), cmp.Or(to.Name, h.ToName) // 后来删了的也叫得出名字
	icon, before, after, other, verb := kit.HandOut, "交给", "", to, "交给"
	if h.To == here {
		icon, before, after, other = kit.HandIn, "", "交来", from
	}
	if h.Back {
		after, verb = "回话", "回话给"
	}
	if h.What == "" || !h.Back && h.Status == HandoverFailed {
		h.What = strings.TrimSpace(h.What + "（没回成：" + h.Reason + "）")
	}
	quiet := s.Of(theme.Body, s.TextColor(theme.Secondary))
	aside(ui.ButtonBase().Label(from.Name + verb + to.Name + "：" + h.What).OnClick(func() { v.Visit(other.ID) })).Children(func() {
		kit.Icon(icon, theme.IconNote, theme.Secondary)
		if before != "" {
			ui.Text(before).Style(quiet, s.Shrink(0))
		}
		whales.Still(other.Look, other.Name, func() whales.State { return whales.Idle }, theme.FaceText)
		ui.Text(other.Name).Style(quiet, s.Shrink(0))
		if after != "" {
			ui.Text(after).Style(quiet, s.Shrink(0))
		}
		ui.Text(h.What).Style(quiet, theme.OneLine)
		kit.Icon("chevron.right", theme.IconTick, theme.Tertiary)
	})
}

// files 是鲸鱼一次交的几个文件，一张卡里一个一行。点开，按空格快速查看，或者拖走。不在了的变淡，说明白。
func (v *Stage) files(t *Thread, fs []artifacts.File) {
	if len(fs) == 0 {
		return
	}
	kit.Card(func() {
		for i, f := range fs {
			if i > 0 {
				kit.Rule(theme.Lead)
			}
			ink, name := theme.Secondary, "打开 "+f.Name
			if f.Gone {
				ink, name = theme.Tertiary, f.Name+"，不在了"
			}
			row := kit.EntryButton(theme.RowTall, name, func() { artifacts.Open(f, v.Shelf) }, func() {
				kit.Icon(FileIcon(f.Name), theme.IconBar, ink)
			}, func() {
				kit.Two(func() {
					n := ui.Text(f.Name).Style(theme.Body, theme.OneLine).TruncateMiddle()
					if f.Gone {
						n.Style(s.TextColor(theme.Secondary))
					}
				}, func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
						if f.Gone {
							ui.Text("不在了").Style(theme.Note, s.Shrink(0))
						} else {
							ui.Text(kit.Bytes(f.Size)).Style(theme.Note, theme.Figures, s.Shrink(0))
						}
						ui.Text(f.Path).Style(theme.Note, theme.OneLine, s.MinWidth(0)).TruncateStart()
					})
				})
			})
			artifacts.Handle(row, f, v.Shelf, v.Peek, func() []artifacts.File { return v.Shelf.Files(t.Whale) })
		}
	})
}

// notice 是应用自己说的话，居中，不和对话混在一起。
func notice(t *Thread, e Entry) {
	icon, ink := "info.circle.fill", theme.Secondary
	switch e.Notice {
	case NoticeStopped:
		icon = "stop.circle.fill"
	case NoticeOffline:
		icon = "wifi.slash"
	case NoticeError:
		icon, ink = "exclamationmark.circle.fill", theme.Bad
	}
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(theme.Hair)).Role(ui.RoleStatus).Children(func() {
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				kit.Icon(icon, theme.IconNote, ink)
				ui.Text(e.Text).Style(theme.Note)
			})
			if e.Undo {
				kit.Button("撤销", kit.Quiet, func() { kit.Tell("没撤销", t.src.Undo(t.Whale, e.ID)) })
			}
			if e.Cut {
				ui.Show(func() bool { return t.last(e.ID) }, func() {
					kit.Button("接着写", kit.Quiet, func() { kit.Tell("没发出去", t.src.Send(t.Whale, Draft{Text: "接着写"})) })
				})
			}
		})
		if e.Detail != "" {
			ui.Text(e.Detail).Style(theme.Note)
		}
	})
}
