package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// jump 是 Cmd+K：一个框里找鲸鱼、文件、后台任务、说过的话和命令。键盘触发的，天天用，所以不做进出场动画。
type jump struct {
	open  *ui.Signal[bool]
	query *ui.Signal[string]
	scope *ui.Signal[scope] // 打了字才管用，关了面板就清掉
}

func newJump() *jump {
	return &jump{open: ui.NewSignal(false), query: ui.NewSignal(""), scope: ui.NewSignal(scope{})}
}

// spot 是一个能去的地方，或者一组的标题。whale 不为 0 时画头像。
type spot struct {
	id, title, detail, icon string
	whale                   int64
	key                     string
	head, said              bool
	do                      func()
	// file 是一个文件，右键有它的全部动作，all 是和它一起翻的。
	file *files.File
	all  func() []files.File
}

// 说过的话最多列几条，为了合掉重复的先多找一些。
const (
	jumpHits  = 8
	jumpReach = 60
)

// spots 是搜到的，分几组：鲸鱼，文件和后台任务，说过的话，技能和记忆，命令。空的组不出现。
// 筛了就只剩找到的东西，鲸鱼、命令、连接器是去处，不列。只要一种时，组的标题就是那一种。
func (w *Window) spots(q string, c scope) []spot {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		c = scope{}
	}
	has := func(ss ...string) bool { return q == "" || strings.Contains(strings.ToLower(strings.Join(ss, " ")), q) }
	var out []spot
	group := func(title string, in []spot) {
		if c.kind != findAny {
			title = c.kind.word()
		}
		if len(in) > 0 {
			out = append(append(out, spot{id: "head-" + title, title: title, head: true}), in...)
		}
	}
	var pod []spot
	for _, k := range w.Roster.Everyone() {
		if !c.on() && has(k.Name, k.Duty) {
			detail := w.Roster.Under(k)
			if k.Archived {
				detail = locales.SidebarArchived()
			}
			pod = append(pod, spot{id: "whale-" + kit.Count1(int(k.ID)), title: k.Name, detail: detail, whale: k.ID, do: func() { w.Go(k.ID) }})
		}
	}
	group(locales.JumpGroupWhales(), pod)
	if q != "" {
		group(locales.JumpGroupWork(), w.things(q, c))
		group(locales.JumpGroupSaid(), w.said(q, c))
		group(locales.JumpGroupKnown(), w.known(q, c))
	}
	if c.on() {
		return out
	}
	var cmds []spot
	for _, g := range w.Commands() {
		for _, k := range g.Commands {
			if k.ID == "" || k.ID == "jump" || strings.HasPrefix(k.ID, "whale-") || !has(k.Title()) || k.Ready != nil && !k.Ready() {
				continue
			}
			sp := spot{id: k.ID, title: strings.TrimSuffix(k.Title(), "…"), icon: k.Icon, do: k.Do}
			if !k.Key.IsZero() {
				sp.key = k.Key.String()
			}
			cmds = append(cmds, sp)
		}
	}
	group(locales.JumpGroupCommands(), cmds)
	return out
}

// said 是说过的话里提到 q 的。同一头鲸鱼说过好几遍一样的，只列最近的一条，写上另有几处。
func (w *Window) said(q string, c scope) []spot {
	if !c.takes(findSaid) {
		return nil
	}
	type once struct {
		whale int64
		text  string
	}
	at, more := map[once]int{}, map[int]int{}
	var hits []chat.Hit
	since, until := c.bounds(w.sv.Now())
	for _, h := range w.sv.Conversations.Search(chat.Quest{Text: q, Whale: c.whale, Since: since, Until: until}, jumpReach) {
		k := once{h.Whale, h.Text}
		if i, ok := at[k]; ok {
			more[i]++
			continue
		}
		at[k] = len(hits)
		hits = append(hits, h)
	}
	var out []spot
	for i, h := range hits[:min(len(hits), c.most(jumpHits))] {
		detail := w.Roster.Find(h.Whale).Name + " · " + kit.When(h.At, w.sv.Now())
		if n := more[i]; n > 0 {
			detail = locales.JumpMorePlaces(detail, n)
		}
		out = append(out, spot{id: "said-" + kit.Count1(int(h.Entry)) + "-" + kit.Count1(int(h.Whale)), title: around(h.Text, q), whale: h.Whale, said: true,
			detail: detail, do: func() { w.showHit(h, q) }})
	}
	return out
}

// around 从提到 q 的地方前面几个字开始截，免得一长段里看不见它。
func around(text, q string) string {
	const lead = 10
	at := strings.Index(strings.ToLower(text), q)
	if at < 0 || at > len(text) {
		return text
	}
	before := []rune(text[:at])
	if len(before) <= lead {
		return text
	}
	return "…" + string(before[len(before)-lead:]) + text[at:]
}

// marked 把命中的字写成半粗。
func marked(text, q string) []ui.Span {
	low, q := strings.ToLower(text), strings.ToLower(strings.TrimSpace(q))
	if q == "" || len(low) != len(text) {
		return []ui.Span{{Text: text}}
	}
	var out []ui.Span
	from := 0
	for {
		i := strings.Index(low[from:], q)
		if i < 0 {
			return append(out, ui.Span{Text: text[from:]})
		}
		out = append(out, ui.Span{Text: text[from : from+i]}, ui.Span{Text: text[from+i : from+i+len(q)], Style: s.FontWeight(s.Semibold)})
		from += i + len(q)
	}
}

func (w *Window) jumpDialog() {
	j := w.jump
	ui.Watch(j.open.Get, func(on, _ bool) {
		if !on {
			j.query.Set("")
			j.scope.Set(scope{})
		}
	})
	kit.Drop(j.open, theme.JumpWidth, func(panel ui.Element) {
		panel.Label(locales.JumpLabel())
		found := ui.NewMemoFunc(func() []spot { return w.spots(j.query.Get(), j.scope.Get()) }, nil)
		pick := ui.NewSignal("")
		first := func() string {
			if f := found.Peek(); len(f) > 0 {
				return f[1].id // 头一个是组的标题
			}
			return ""
		}
		type asked struct {
			q string
			c scope
		}
		ui.Watch(func() asked { return asked{j.query.Get(), j.scope.Get()} }, func(_, _ asked) { pick.Set(first()) })
		at := func() int {
			for i, sp := range found.Peek() {
				if sp.id == pick.Peek() {
					return i
				}
			}
			return 0
		}
		run := func(sp spot) {
			j.open.Set(false)
			w.c.Post(sp.do) // 等焦点回到原处再做，不然新开的输入框会被抢走焦点
		}
		var list *ui.ListElement[spot, string]
		var field ui.Element
		move := func(step int) {
			f := found.Peek()
			if len(f) == 0 {
				return
			}
			i := at() + step
			for i > 0 && i < len(f) && f[i].head {
				i += step
			}
			if i <= 0 || i >= len(f) {
				list.ScrollTo(min(max(i, 0), len(f)-1), 0) // 到头了，让最上面那组的标题也露出来
				return
			}
			pick.Set(f[i].id)
			list.ScrollTo(i, 0)
		}
		ui.Row().Style(s.Width(s.Fill), s.Height(theme.Pt(theme.RowHead)), s.Padding(0, theme.LG), s.Gap(theme.SM), s.Align(s.Center), s.Shrink(0)).Children(func() {
			kit.Icon("magnifyingglass", theme.IconRow, theme.Secondary)
			field = ui.TextInput(j.query).Placeholder(locales.SidebarSearch()).OnTextKey(func(k ui.TextKey) bool {
				switch k.Key {
				case ui.KeyDown:
					move(1)
				case ui.KeyUp:
					move(-1)
				case ui.KeyEnter:
					if f := found.Peek(); len(f) > 0 {
						run(f[at()])
					}
				default:
					return false
				}
				return true
			}).Label(locales.JumpLabel()).AutoFocus().FocusRing(false).Style(s.Grow(1), s.Height(s.Fill), s.Background(s.Transparent), s.BorderWidth(0), s.Padding(0), theme.Body, s.PlaceholderColor(theme.Secondary))
		})
		ui.Show(func() bool { return strings.TrimSpace(j.query.Get()) != "" }, func() {
			w.scopes(j.scope, func() { w.c.Post(func() { field.Focus() }) }) // 接着打字
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(theme.Line), s.Background(theme.Separator), s.Shrink(0))
		ui.Show(func() bool { return len(found.Get()) > 0 }, func() {
			list = ui.List(found, func(sp spot) string { return sp.id }, func(sp spot, row ui.ListRow) {
				if sp.head {
					ui.Text(sp.title).Style(theme.Section, s.Padding(0, theme.SM)).Role(ui.RoleHeading)
					row.Element().Style(s.Justify(s.End), s.PaddingBottom(theme.XS))
					return
				}
				w.spot(sp, j.query.Peek(), row)
				row.Element().OnClick(func() { run(sp) })
				if sp.file != nil {
					w.Peek.Spot(*sp.file).Menu(row.Element(), sp.all)
				}
			}).Header(func(sp spot) bool { return sp.head }).Select(pick).KeepFocus().SelectionColor(theme.Chosen).SelectionTextColor(theme.OnAccent).RowHeight(theme.JumpRow).
				RowLabel(func(sp spot) string { return kit.Say(sp.title, sp.detail) })
			// 高度总是整行，底边不会切在一行中间。
			rows := func() float32 { return float32(min(len(found.Get()), theme.JumpRows)) }
			list.RowStyle(s.Of(s.Radius(theme.RadiusRow))).Label(locales.JumpResults()).Style(s.Width(s.Fill), s.Padding(0, theme.SM, theme.SM, theme.SM), s.Height(func() s.Length { return s.Px(rows()*theme.JumpRow*theme.Ratio() + theme.SM) }))
			ui.Effect(func() { list.RowHeight(theme.JumpRow * theme.Ratio()) })
		}, func() {
			ui.Text(locales.CommonNotFound()).Style(theme.Body, s.TextColor(theme.Secondary), s.Padding(theme.XL), s.TextAlign(s.Center), s.Width(s.Fill)).Role(ui.RoleStatus)
		})
	})
}

func (w *Window) spot(sp spot, q string, row ui.ListRow) {
	ink := func(usual s.Color) func() s.Color {
		return func() s.Color {
			if row.Selected() {
				return theme.OnAccent
			}
			return usual
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, theme.SM), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
		if sp.whale != 0 {
			k := w.Roster.Peek(sp.whale)
			whales.Still(k.Look, k.Name, func() whales.State { return w.Roster.Find(sp.whale).State }, theme.FaceSmall)
		} else {
			ui.Box().Style(s.Size(theme.FaceSmall), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.DynamicOn(row.Selected, func(bool) { kit.Icon(sp.icon, theme.IconRow, ui.Untrack(ink(theme.Secondary))) })
			})
		}
		// 说过的话让正文缩，鲸鱼让近况缩：要紧的那段总是完整的。
		give, keep := s.Of(s.Grow(1), s.MinWidth(0)), s.Shrink(0)
		title, detail := keep, give
		if sp.said {
			title, detail = give, keep
		}
		ui.Spans(marked(sp.title, q)).Style(theme.Body, theme.OneLine, title, s.TextColor(ink(theme.Label)))
		ui.Text(sp.detail).Style(theme.Note, theme.Figures, theme.OneLine, detail, s.TextColor(ink(theme.Secondary)))
		if sp.key != "" {
			ui.Text(sp.key).Style(theme.Note, s.Shrink(0), s.TextColor(ink(theme.Secondary)))
		}
	})
}
