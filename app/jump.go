package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// jump 是 Cmd+K：一个框里找鲸鱼、命令、说过的话。键盘触发的，天天用，所以不做进出场动画。
type jump struct {
	open  *ui.Signal[bool]
	query *ui.Signal[string]
}

func newJump() *jump { return &jump{open: ui.NewSignal(false), query: ui.NewSignal("")} }

// spot 是一个能去的地方。whale 不为 0 时画头像。
type spot struct {
	id, title, detail, icon string
	whale                   int64
	key                     string
	do                      func()
}

const jumpHits = 8

func (w *Window) spots(q string) []spot {
	q = strings.ToLower(strings.TrimSpace(q))
	has := func(ss ...string) bool { return q == "" || strings.Contains(strings.ToLower(strings.Join(ss, " ")), q) }
	var out []spot
	if has("等你处理") {
		out = append(out, spot{id: "inbox", title: "等你处理", detail: kit.Count1(len(w.items.Get())) + " 件", icon: kit.Inbox, do: func() { w.Go(0) }})
	}
	for _, k := range w.Roster.All.Get() {
		if has(k.Name, k.Duty) {
			out = append(out, spot{id: "whale-" + kit.Count1(int(k.ID)), title: k.Name, detail: k.Line(), whale: k.ID, do: func() { w.Go(k.ID) }})
		}
	}
	for _, g := range w.Commands() {
		for _, k := range g.Commands {
			if k.ID == "" || k.ID == "jump" || k.ID == "inbox" || strings.HasPrefix(k.ID, "whale-") || !has(k.Title) || k.Ready != nil && !k.Ready() {
				continue
			}
			sp := spot{id: k.ID, title: strings.TrimSuffix(k.Title, "…"), icon: k.Icon, do: k.Do}
			if !k.Key.IsZero() {
				sp.key = k.Key.String()
			}
			out = append(out, sp)
		}
	}
	if q != "" {
		for _, h := range w.sv.Conversations.Search(q, jumpHits) {
			out = append(out, spot{id: "said-" + kit.Count1(int(h.Entry)) + "-" + kit.Count1(int(h.Whale)), title: around(h.Text, q), whale: h.Whale,
				detail: w.Roster.Find(h.Whale).Name + "　" + kit.When(h.At, w.sv.Now()), do: func() { w.show(h.Whale, h.Entry) }})
		}
	}
	return out
}

// around 从提到 q 的地方前面几个字开始截，免得一长段里看不见它。
func around(text, q string) string {
	const lead = 10
	at := strings.Index(strings.ToLower(text), q)
	if at < 0 {
		return text
	}
	before := []rune(text[:at])
	if len(before) <= lead {
		return text
	}
	return "…" + string(before[len(before)-lead:]) + text[at:]
}

func (w *Window) jumpDialog() {
	j := w.jump
	ui.Watch(j.open.Get, func(on, _ bool) {
		if !on {
			j.query.Set("")
		}
	})
	kit.Drop(j.open, theme.JumpWidth, func(panel ui.Element) {
		panel.Label("搜索和跳转")
		found := ui.NewMemoFunc(func() []spot { return w.spots(j.query.Get()) }, nil)
		pick := ui.NewSignal("")
		first := func() string {
			if f := found.Peek(); len(f) > 0 {
				return f[0].id
			}
			return ""
		}
		pick.Set(first())
		ui.Watch(j.query.Get, func(string, string) { pick.Set(first()) })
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
		move := func(step int) {
			f := found.Peek()
			if len(f) == 0 {
				return
			}
			i := min(max(at()+step, 0), len(f)-1)
			pick.Set(f[i].id)
			list.ScrollTo(i, 0)
		}
		ui.Row().Style(s.Width(s.Fill), s.Height(theme.BarHeight), s.Padding(0, theme.LG), s.Gap(theme.MD), s.Align(s.Center), s.Shrink(0)).Children(func() {
			kit.Icon("magnifyingglass", theme.IconBar, theme.Secondary)
			ui.TextInput(j.query).Placeholder("找鲸鱼、命令、说过的话").OnTextKey(func(k ui.TextKey) bool {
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
			}).Label("搜索和跳转").AutoFocus().FocusRing(false).Style(s.Grow(1), s.Height(s.Fill), s.Background(s.Transparent), s.BorderWidth(0), s.Padding(0), s.FontSize(theme.Pt(theme.SizeTitle+1)), s.PlaceholderColor(theme.Tertiary))
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(0.5), s.Background(theme.Line), s.Shrink(0))
		ui.Show(func() bool { return len(found.Get()) > 0 }, func() {
			list = ui.List(found, func(sp spot) string { return sp.id }, func(sp spot, row ui.ListRow) {
				w.spot(sp)
				row.Element().OnClick(func() { run(sp) })
			}).Select(pick).KeepFocus().SelectionColor(theme.Chosen).EstimatedRowHeight(theme.TrayRow).
				RowLabel(func(sp spot) string { return sp.title + "，" + sp.detail })
			list.RowStyle(s.Of(s.Radius(theme.RadiusRow))).Label("结果").Style(s.Width(s.Fill), s.MaxHeight(theme.JumpHeight), s.Padding(theme.SM))
		}, func() {
			ui.Text("没找到").Style(theme.Label, s.TextColor(theme.Secondary), s.Padding(theme.XXL), s.TextAlign(s.Center), s.Width(s.Fill)).Role(ui.RoleStatus)
		})
	})
}

func (w *Window) spot(sp spot) {
	ui.Row().Style(s.Width(s.Fill), s.Height(theme.Pt(theme.TrayRow)), s.Padding(0, theme.RowInset), s.Gap(theme.RowInset), s.Align(s.Center)).Children(func() {
		if sp.whale != 0 {
			k := w.Roster.Peek(sp.whale)
			whales.Face(k.Look, k.Name, func() whales.State { return w.Roster.Find(sp.whale).State }, theme.FaceSmall)
		} else {
			ui.Box().Style(s.Size(theme.FaceSmall), s.Align(s.Center), s.Justify(s.Center)).Children(func() { kit.Icon(sp.icon, theme.IconBar, theme.Secondary) })
		}
		// 说过的话让正文缩，鲸鱼让近况缩：要紧的那段总是完整的。
		give, keep := s.Of(s.Grow(1), s.MinWidth(0)), s.Shrink(0)
		title, detail := keep, give
		if strings.HasPrefix(sp.id, "said-") {
			title, detail = give, keep
		}
		ui.Text(sp.title).Style(theme.Label, theme.OneLine, title)
		ui.Text(sp.detail).Style(theme.Small, theme.OneLine, s.TextColor(theme.Tertiary), detail)
		if sp.key != "" {
			ui.Text(sp.key).Style(theme.Small, s.TextColor(theme.Tertiary), s.Shrink(0))
		}
	})
}
