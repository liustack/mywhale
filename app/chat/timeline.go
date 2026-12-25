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
	Desk  approvals.Desk
	Board tasks.Board
	Shelf artifacts.Shelf
	Now   func() time.Time
	// Whale 找一头鲸鱼，Visit 切到它。
	Whale func(id int64) whales.Whale
	Visit func(id int64)
	// Foot 是输入区有多高，对话给它让出地方。
	Foot *ui.Signal[float32]
	// Found 标出找到的字，没在找就是空的。
	Found *ui.TextHighlight

	md markdown.Options
}

// Options 是鲸鱼的话怎么排，全部对话共用一份。
func (v *Stage) options() *markdown.Options {
	if v.md.Theme == nil {
		v.md = markdown.Options{PreserveLineBreaks: true, ShareSelection: true, Theme: theme.Markdown()}
	}
	return &v.md
}

// headroom 是对话顶上给浮着的那排控件让出的地方。
const headroom = theme.BarHeight + theme.SM

// Timeline 画一条对话。
func Timeline(t *Thread, v *Stage) {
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
		t.list.AlwaysBounce() // 话少时也拉得动，和「信息」一样
		t.list.Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Dynamic(func() s.Attr {
			return s.Padding(headroom, theme.XL, v.Foot.Get()+theme.LG, theme.XL)
		}))
	})
	t.restore()
	ui.OnCleanup(func() { t.list = nil })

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
			t.at = Spot{ls[first].id, t.list.Bounds().Y + headroom - ls[first].el.Bounds().Y}
		}
	})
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

// row 是一行：上面留多少白由和前一条的关系定。同一边的贴近，换人说话拉开。
func (v *Stage) row(t *Thread, l *line) {
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		ui.Column().Group().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column)), s.Dynamic(func() s.Attr {
			prev := l.prev.Get()
			gap := theme.XL
			switch {
			case prev == nil || apart(prev, l):
				gap = 0
			case side(prev.kind) == side(l.kind):
				gap = theme.MD
			}
			return s.PaddingTop(gap)
		})).Children(func() {
			ui.Show(func() bool { return apart(l.prev.Get(), l) }, func() { v.dateline(l) })
			v.entry(t, l)
		})
	})
}

func (v *Stage) dateline(l *line) {
	at := l.entry.Peek().At
	ui.Row().Style(s.Justify(s.Center), s.Padding(theme.XL, 0, theme.LG, 0)).Children(func() {
		ui.Text(kit.Day(at, v.Now())+" "+kit.Clock(at)).Style(theme.Caption, theme.Figures).Unselectable()
	})
}

func (v *Stage) entry(t *Thread, l *line) {
	switch l.kind {
	case User:
		v.yours(t, l)
	case Whale:
		v.theirs(l)
	case Task:
		id := l.entry.Peek().Task
		task := kit.Follow(v.Board.Watch, func() tasks.Task { k, _ := v.Board.Task(id); return k })
		ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
			ui.Show(func() bool { return l.text.Get() != "" }, func() { ui.Text(l.text).Style(theme.Small) })
			tasks.Card(task.Get, v.Board, v.Now)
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
					activity(l, *e.Activity)
				case Approval:
					approvals.RequestCard(*e.Request, v.Desk, fresh, func() bool { return t.Waiting() == e.Request.ID })
				case Question:
					approvals.QuestionCard(*e.Question, v.Desk, fresh)
				case Handoff:
					v.handoff(t.Whale, *e.Handover)
				case File:
					ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
						if e.Text != "" {
							ui.Text(e.Text).Style(theme.Body)
						}
						for _, f := range e.Files {
							v.file(f)
						}
					})
				case Notice:
					notice(t, e)
				}
			})
		})
	}
}

// yours 是你的话：附件在上，话在一个墨色的泡里，靠右。
func (v *Stage) yours(t *Thread, l *line) {
	e := l.entry.Peek()
	ui.Column().Style(s.Width(s.Fill), s.Align(s.End), s.Gap(theme.SM)).Children(func() {
		if len(e.Attachments) > 0 {
			attached(e.Attachments)
		}
		if e.Text != "" {
			b := ui.Text(l.text).Style(theme.Body, s.TextColor(theme.OnInk), s.Background(theme.Ink), s.Radius(theme.RadiusBubble),
				s.Padding(theme.SM+1, theme.MD+theme.Hair), s.MaxWidth(s.Percent(theme.BubbleShare)), s.SelectionColor(theme.InkSelection),
				ui.Animate(&ui.Transition{Animation: theme.Fade, Opacity: true}),
				s.Dynamic(func() s.Attr {
					if l.entry.Get().Delivery == Sending {
						return s.Opacity(0.62)
					}
					return s.Opacity(1)
				}))
			b.ContextMenu(func(m *ui.Menu) {
				m.EditItems()
				m.Item("拷贝这一条").OnClick(func() { ui.Current().WriteClipboard(l.text.Peek()) })
			})
		}
		ui.DynamicOn(func() Delivery { return l.entry.Get().Delivery }, func(d Delivery) {
			switch d {
			case Unsent:
				ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center)).Children(func() {
					kit.Icon("exclamationmark.circle.fill", theme.IconNote, theme.Coral)
					ui.Text("没发出去").Style(s.FontSize(theme.Pt(theme.SizeSmall)), s.TextColor(theme.Coral))
					kit.Button("重试", kit.Quiet, func() { kit.Tell("没发出去", t.src.Retry(t.Whale, l.id)) }).Style(s.Height(22), s.Padding(0, theme.SM))
				}).Role(ui.RoleStatus)
			case Sending:
				ui.Text("发送中").Style(theme.Caption).Role(ui.RoleStatus)
			case Sent:
				// 只有最后一句写「已送达」，旧的不用一直挂着。
				ui.Show(func() bool { return t.lastYours() == l && v.fresh(l) }, func() {
					ui.Text("已送达").Style(theme.Caption)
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
		ui.Image(pics[i]).Label(named[i].Name).Style(s.Width(w*k), s.Height(h*k), s.Radius(theme.RadiusCard), s.BorderWidth(0.5), s.BorderColor(theme.Line))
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

func fileChip(name, detail string) ui.Element {
	return ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), s.Height(theme.Pt(theme.Composer)), s.Padding(0, theme.MD), s.Radius(theme.RadiusCard), s.Background(theme.Sheet), s.MaxWidth(theme.Thumb*1.4)).Children(func() {
		kit.Icon(FileIcon(name), theme.IconBar, theme.Secondary)
		ui.Column().Style(s.MinWidth(0)).Children(func() {
			ui.Text(name).Style(theme.Small, s.FontWeight(s.Medium), s.TextColor(theme.Text), theme.OneLine).TruncateMiddle()
			ui.Text(detail).Style(theme.Caption, theme.Figures, theme.OneLine)
		})
	})
}

// theirs 是鲸鱼的话。不装框，直接写在底上，读着像文章。还没写出字时是「在想」。
func (v *Stage) theirs(l *line) {
	ui.Show(func() bool { return !l.done.Get() && l.text.Get() == "" }, func() {
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center), kit.Arrive).Children(func() {
			kit.Pulse(theme.IconNote.Size, theme.Accent)
			ui.Text("在想").Style(theme.Small)
		}).Role(ui.RoleStatus)
	}, func() {
		md := markdown.Stream(l.text, l.done, v.options())
		md.Style(s.Width(s.Fill))
	})
}

// activity 是一串工具动作。默认一行说清做了什么，点开看每一步。
func activity(l *line, a Activity) {
	head := ui.ButtonBase().Expanded(l.open).Label(func() string { return summary(a) }).OnClick(func() { l.open.Set(!l.open.Peek()) }).
		Style(s.Gap(theme.SM), s.Height(theme.Pt(theme.Control)), s.Padding(0, theme.SM), s.Margin(0, 0, 0, -theme.SM), s.Radius(theme.RadiusControl), s.AlignSelf(s.Start), s.MaxWidth(s.Fill),
			s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Pressed)))
	head.Children(func() {
		ui.Box().Style(s.Size(theme.IconNote.Size), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(func() {
			switch {
			case a.Running:
				kit.Pulse(theme.IconNote.Size, theme.Accent)
			case failed(a):
				kit.Icon("exclamationmark.triangle.fill", theme.IconNote, theme.Coral)
			default:
				kit.Icon("checkmark", theme.IconNote, theme.Tertiary)
			}
		})
		ui.Text(summary(a)).Style(theme.Small, theme.OneLine)
		kit.Chevron(l.open.Get)
	})
	ui.Show(l.open, func() {
		ui.Column().Style(s.Margin(theme.XS, 0, theme.XS, theme.IconNote.Size/2-0.5), s.Padding(0, 0, 0, theme.LG), s.BorderWidth(0, 0, 0, 1), s.BorderColor(theme.Line), s.Gap(theme.SM)).Children(func() {
			for _, st := range a.Steps {
				step(st)
			}
		})
	})
}

func step(st Step) {
	ui.Column().Style(s.Gap(theme.Hair), s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Gap(theme.SM), s.Align(s.Baseline)).Children(func() {
			ui.Text(st.Verb).Style(theme.Small, s.FontWeight(s.Medium), s.Shrink(0))
			ui.Text(st.Object).Style(theme.Mono, theme.OneLine, s.Grow(1), s.MinWidth(0))
			if st.Took > 0 {
				ui.Text(took(st.Took)).Style(theme.Caption, theme.Figures, s.Shrink(0))
			}
		})
		if st.Output != "" {
			ink := theme.Tertiary
			if st.Failed {
				ink = theme.Coral
			}
			ui.Text(st.Output).Style(theme.Mono, s.FontSize(theme.Pt(theme.SizeCaption)), s.TextColor(ink), s.MaxLines(8), s.LineHeight(1.3))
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

// summary 把一串动作说成一句话。还在做的时候说正在做的那一步。
func summary(a Activity) string {
	if n := len(a.Steps); a.Running && n > 0 {
		return "正在" + a.Steps[n-1].Verb + " " + a.Steps[n-1].Object
	}
	var order []string
	count := map[string]int{}
	for _, st := range a.Steps {
		if count[st.Verb] == 0 {
			order = append(order, st.Verb)
		}
		count[st.Verb]++
	}
	unit := map[string]string{"读": "个文件", "改": "个文件", "写": "个文件", "运行": "条命令"}
	var parts []string
	for _, v := range order {
		if u := unit[v]; u != "" {
			parts = append(parts, fmt.Sprintf("%s了 %d %s", v, count[v], u))
		} else {
			parts = append(parts, fmt.Sprintf("%s了 %d 次", v, count[v]))
		}
	}
	out := strings.Join(parts, "，")
	if failed(a) {
		out += "，有一步没成"
	}
	return out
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
	ui.ButtonBase().Label(from.Name+verb+to.Name+"："+h.What).OnClick(func() { v.Visit(other.ID) }).
		Style(s.Gap(theme.SM), s.Height(theme.Pt(theme.Control)), s.Padding(0, theme.SM), s.Margin(0, 0, 0, -theme.SM), s.Radius(theme.RadiusControl), s.AlignSelf(s.Start), s.MaxWidth(s.Fill),
			s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Pressed))).
		Children(func() {
			kit.Icon(icon, theme.IconNote, theme.Tertiary)
			if before != "" {
				ui.Text(before).Style(theme.Small, s.Shrink(0))
			}
			whales.Face(other.Look, other.Name, func() whales.State { return whales.Idle }, theme.FaceInline)
			ui.Text(other.Name).Style(theme.Small, s.FontWeight(s.Medium), s.TextColor(theme.Text), s.Shrink(0))
			if after != "" {
				ui.Text(after).Style(theme.Small, s.Shrink(0))
			}
			ui.Text(h.What).Style(theme.Small, theme.OneLine)
			kit.Icon("chevron.right", theme.IconTick, theme.Tertiary)
		})
}

// file 是鲸鱼交的一个文件。点开，或者在访达里显示。
func (v *Stage) file(f artifacts.File) {
	card := ui.ButtonBase().Label("打开 "+f.Name).OnClick(func() { kit.Tell("没打开", v.Shelf.Open(f.ID)) }).
		Style(s.Gap(theme.MD), s.Align(s.Center), s.AlignSelf(s.Start), s.Padding(theme.MD), s.Radius(theme.RadiusCard), s.Background(theme.Sheet), s.MinWidth(theme.Thumb*1.5), kit.Tactile,
			s.Hover(s.Background(theme.Well)))
	card.ContextMenu(func(m *ui.Menu) {
		m.Item("打开").OnClick(func() { kit.Tell("没打开", v.Shelf.Open(f.ID)) })
		m.Item("在访达里显示").OnClick(func() { kit.Tell("没打开", v.Shelf.Reveal(f.ID)) })
	})
	card.Children(func() {
		artifacts.Thumb(FileIcon(f.Name))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(f.Name).Style(theme.Label, s.FontWeight(s.Medium), theme.OneLine)
			ui.Text(kit.Bytes(f.Size)+"　"+f.Path).Style(theme.Caption, theme.Figures, theme.OneLine)
		})
	})
}

// notice 是应用自己说的话，居中，不和对话混在一起。
func notice(t *Thread, e Entry) {
	icon, ink := "info.circle.fill", theme.Tertiary
	switch e.Notice {
	case NoticeStopped:
		icon = "stop.circle.fill"
	case NoticeOffline:
		icon, ink = "wifi.slash", theme.Secondary
	case NoticeError:
		icon, ink = "exclamationmark.triangle.fill", theme.Coral
	}
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(theme.Hair)).Role(ui.RoleStatus).Children(func() {
		ui.Row().Style(s.Gap(theme.XS+1), s.Align(s.Center)).Children(func() {
			kit.Icon(icon, theme.IconNote, ink)
			ui.Text(e.Text).Style(theme.Small)
			if e.Undo {
				kit.Button("撤销", kit.Quiet, func() { kit.Tell("没撤销", t.src.Undo(t.Whale, e.ID)) })
			}
		})
		if e.Detail != "" {
			ui.Text(e.Detail).Style(theme.Caption)
		}
	})
}
