package app

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Quick 是全局快捷键叫出来的小面板：一行字，发给一头鲸鱼，发完就走，不用把整个应用翻到前面。
// 默认发给你最近说过话的那头。写了没发的，关掉再叫出来还在。
type Quick struct {
	// Away 收起面板，Open 收起它再打开主窗口，停在 whale 的最新一条，0 是只打开。
	Away func()
	Open func(whale int64)
	// Fit 请窗口长到 height 那么高，上边不动。
	Fit func(height float32)
	// Stay 是文件拖到了面板上，把键盘要回来，接着写。
	Stay func()

	w     *Window
	pod   *ui.Signal[[]whales.Whale] // 能发给谁，归档了的不算
	sick  *ui.Signal[health.Problem]
	to    *ui.Signal[int64]
	draft *chat.Quick
	// picking 是正在挑发给谁，query 是挑的时候打的字。
	picking *ui.Signal[bool]
	query   *ui.Signal[string]
	// said 是刚才没办成的事，动一下就收走。
	said *ui.Signal[quickLine]
}

// quickLine 是面板里那一行字下面说的一句。stops 是不解决就发不出去，旁边给一颗打开主窗口的按钮。
type quickLine struct {
	title, detail string
	stops         bool
}

// minding 记下你最近跟谁说过话。
type minding struct {
	chat.Conversations
	said func(whale int64)
}

func (m minding) Send(whale int64, d chat.Draft) error {
	err := m.Conversations.Send(whale, d)
	if err == nil {
		m.said(whale)
	}
	return err
}

func (m minding) Begin(d chat.Draft) (int64, error) {
	whale, err := m.Conversations.Begin(d)
	if err == nil {
		m.said(whale)
	}
	return whale, err
}

func newQuick(w *Window, saved Saved) *Quick {
	q := &Quick{
		Away: func() {}, Open: func(int64) {}, Fit: func(float32) {}, Stay: func() {},
		w: w, pod: ui.NewSignalFunc(whales.Here(w.sv.Whales.Whales()), nil), sick: ui.NewSignal(w.sv.Health.Problem()),
		to: ui.NewSignal(saved.QuickTo), draft: chat.NewQuick(w.sv.Conversations, saved.QuickTo, saved.Quick),
		picking: ui.NewSignal(false), query: ui.NewSignal(""), said: ui.NewSignal(quickLine{}),
	}
	q.draft.Send, q.draft.Skipped = q.send, q.skipped
	q.aim()
	return q
}

// Quick 是小面板，和主窗口一起做好，一直是同一个。
func (w *Window) Quick() *Quick { return w.quick }

// Come 在面板要出来时叫：挑到一半的不留，没写东西就重新对准最近说过话的那头，光标在字里。
func (q *Quick) Come() {
	q.refresh()
	q.aim()
	q.said.Set(quickLine{})
	q.pick(false)
	q.draft.Focus()
}

func (q *Quick) refresh() {
	q.pod.Set(whales.Here(q.w.sv.Whales.Whales()))
	q.sick.Set(q.w.sv.Health.Problem())
}

// aim 定发给谁。写了一半的还是发给原来那头，除非它已经不在了。
func (q *Quick) aim() {
	all := q.pod.Peek()
	here := func(id int64) bool { return slices.ContainsFunc(all, func(k whales.Whale) bool { return k.ID == id }) }
	switch to := q.to.Peek(); {
	case here(to) && !ui.Untrack(q.draft.Empty):
	case here(q.w.talked):
		q.point(q.w.talked)
	case here(q.w.whale.Peek()): // 还没跟谁说过话，就是主窗口里看着的那头
		q.point(q.w.whale.Peek())
	case len(all) > 0:
		q.point(all[0].ID)
	default:
		q.point(0)
	}
}

// point 改成发给 whale，草稿不动。
func (q *Quick) point(whale int64) {
	q.to.Set(whale)
	q.draft.Whale = whale
}

// whale 是要发给的那头，绑定里读会跟着变。
func (q *Quick) whale() whales.Whale {
	all, to := q.pod.Get(), q.to.Get()
	if i := slices.IndexFunc(all, func(k whales.Whale) bool { return k.ID == to }); i >= 0 {
		return all[i]
	}
	return whales.Whale{}
}

// line 是此刻该说的那一句，没什么可说就是零值。
func (q *Quick) line() quickLine {
	if p := q.sick.Get(); health.Stops(p) {
		return quickLine{title: health.Say(p), stops: true}
	}
	if len(q.pod.Get()) == 0 {
		return quickLine{title: locales.QuickNobody(), stops: true}
	}
	if l := q.said.Get(); l != (quickLine{}) {
		return l
	}
	if p := q.sick.Get(); p == health.Offline {
		return quickLine{title: health.Say(p)}
	}
	return quickLine{}
}

// send 发出去，面板就收起来。open 是发完打开主窗口，什么都没写也打开。返回发出去了没有。
func (q *Quick) send(text string, open bool) bool {
	d := chat.Draft{Text: strings.TrimSpace(text), Attachments: q.draft.Files.Peek()}
	if d.Empty() || ui.Untrack(q.line).stops {
		if open {
			q.Open(q.to.Peek())
		}
		return false
	}
	if err := q.draft.Give(d); err != nil {
		q.said.Set(quickLine{title: locales.ChatUnsent(), detail: err.Error()})
		return false
	}
	if open {
		q.Open(q.to.Peek())
	} else {
		q.Away()
	}
	return true
}

func (q *Quick) skipped(n int) {
	q.said.Set(quickLine{title: locales.WindowDropRefused(n), detail: locales.WindowDropRefusedDetail()})
}

// pick 打开或收起挑鲸鱼的那一列。
func (q *Quick) pick(on bool) {
	q.query.Set("")
	q.picking.Set(on && len(q.pod.Peek()) > 0)
}

// choose 换一头，写好的都留着。
func (q *Quick) choose(whale int64) {
	q.point(whale)
	q.pick(false)
}

// found 是名字里有打的那几个字的鲸鱼，和左栏一个次序。
func (q *Quick) found() (out []whales.Whale) {
	word := strings.ToLower(strings.TrimSpace(q.query.Get()))
	for _, k := range q.pod.Get() {
		if strings.Contains(strings.ToLower(k.Name), word) {
			out = append(out, k)
		}
	}
	return out
}

// Latest 切到一头鲸鱼，停在最新一条，在小面板里发完打开主窗口时叫。
func (w *Window) Latest(whale int64) {
	w.show(whale, 0)
	w.threadOf(whale).ToLatest()
}

// View 画小面板。
func (q *Quick) View() {
	c := ui.Current()
	theme.ApplyAt(c, q.w.Text.Get)
	again := func() { c.Post(q.refresh) }
	ui.OnCleanup(q.w.sv.Whales.Watch(again))
	ui.OnCleanup(q.w.sv.Health.Watch(again))
	ui.Watch(q.draft.Text.Get, func(_, _ string) { q.said.Set(quickLine{}) })
	ui.Watch(func() string { l := q.line(); return kit.Say(l.title, l.detail) }, func(now, _ string) {
		if now != "" {
			c.Announce(now)
		}
	})

	over := ui.NewSignal(false)
	box := ui.Column().Label(locales.QuickLabel()).Role(ui.RoleGroup).Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative), s.Overflow(s.Clip),
		s.Radius(theme.QuickRadius), s.Background(theme.Raised), s.BorderWidth(theme.Hairline), s.BorderColor(theme.Separator))
	box.OnFileDragOver(over.Set).OnFileDrop(func(paths []string) {
		q.pick(false)
		q.said.Set(quickLine{})
		if n := q.draft.Attach(paths...); n > 0 {
			q.skipped(n)
		}
		q.Stay()
		q.draft.Focus()
	})
	var size ui.Reader[ui.Size] // 量的是里面的东西。底铺满窗口，窗口的高是整数，差的那一点不会露出来
	box.Children(func() {
		in := ui.Column().Style(s.Width(s.Fill), s.Shrink(0))
		size = in.Size()
		in.Children(func() {
			ui.Show(q.picking, q.picker, func() {
				q.draft.View(q.chip, func(ui.TextKey) bool { return false })
				q.under()
			})
		})
		ui.Show(over, func() {
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Background(theme.Dropping))
		})
	})
	ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) {
		if h > 0 {
			q.Fit(h)
		}
	})
	q.keys()
}

// keys 是面板自己的几个键。主窗口的菜单这时让开了，见 Window.Hush。
func (q *Quick) keys() {
	ui.Shortcut(0, ui.KeyEscape, func() {
		if q.picking.Peek() {
			q.pick(false)
			return
		}
		q.Away()
	})
	ui.Shortcut(ui.Cmd, ui.KeyK, func() { q.pick(!q.picking.Peek()) })
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() { // 键盘不在字里的时候
		if !q.picking.Peek() {
			q.send(q.draft.Text.Peek(), true)
		}
	})
	for i, k := range digitKeys {
		ui.Shortcut(ui.Cmd, k, func() {
			if all := q.pod.Peek(); i < len(all) {
				q.choose(all[i].ID)
			}
		})
	}
}

// chip 是发给谁：头像和名字，点一下换。
func (q *Quick) chip() {
	name := func() string { return q.whale().Name }
	ui.Show(func() bool { return q.whale().ID != 0 }, func() {
		b := ui.ButtonBase().Label(func() string { return locales.QuickTo(name()) }).OnClick(func() { q.pick(true) }).Style(
			s.Height(theme.Pt(theme.HeightLarge)), s.MaxWidth(theme.Pt(theme.QuickChip)), s.Padding(0, theme.SM, 0, theme.Hair), s.Gap(theme.XS), s.Align(s.Center), s.AlignSelf(s.Start), s.Shrink(0),
			s.Radius(theme.RadiusRound), s.Background(theme.Fill), s.Pressed(s.Background(theme.Held)))
		kit.Hinted(b, locales.QuickSwitch, ui.Cmd, ui.KeyK).Children(func() {
			ui.DynamicOn(func() whales.Look { return q.whale().Look }, func(l whales.Look) {
				whales.Still(l, name, func() whales.State { return q.whale().State }, theme.FaceSmall)
			})
			ui.Text(name).Style(theme.Body, theme.OneLine, s.MinWidth(0))
			kit.Icon("chevron.down", theme.IconTick, theme.Secondary)
		})
	})
}

// under 是那一行字下面的一句，没什么可说就不在。
func (q *Quick) under() {
	ui.DynamicOn(q.line, func(l quickLine) {
		if l == (quickLine{}) {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(theme.SM), s.Padding(0, theme.QuickPad, theme.QuickPad, theme.QuickPad+theme.SM)).Role(ui.RoleStatus).Children(func() {
			ui.Text(l.title).Style(theme.Note, s.MinWidth(0))
			if l.detail != "" {
				ui.Text(l.detail).Style(theme.Note, s.MinWidth(0), s.Grow(1))
			}
			if l.stops {
				ui.Box().Style(s.Grow(1))
				kit.Button(locales.QuickOpen(), kit.Plain, func() { q.Open(q.to.Peek()) }).Style(s.Shrink(0))
			}
		})
	})
}

// picker 是挑发给谁：那一行变成找鲸鱼的，底下列出来，上下键挑，回车定。
func (q *Quick) picker() {
	found := ui.NewMemoFunc(q.found, nil)
	at := ui.NewSignal(q.to.Peek())
	ui.Watch(q.query.Get, func(word, _ string) {
		f := found.Peek()
		switch {
		case word == "": // 一打开停在这会儿的那头，像系统的弹出菜单
			at.Set(q.to.Peek())
		case len(f) > 0:
			at.Set(f[0].ID)
		default:
			at.Set(0)
		}
	})
	index := func() int {
		return slices.IndexFunc(found.Peek(), func(k whales.Whale) bool { return k.ID == at.Peek() })
	}
	var list *ui.ListElement[whales.Whale, int64]
	move := func(step int) {
		if f, i := found.Peek(), index()+step; i >= 0 && i < len(f) {
			at.Set(f[i].ID)
			list.ScrollTo(i, 0)
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(theme.SM), s.Padding(theme.QuickPad), s.Shrink(0)).Children(func() {
		ui.Box().Style(s.Size(theme.HeightLarge), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(func() {
			kit.Icon("magnifyingglass", theme.IconRow, theme.Secondary)
		})
		ui.TextInput(q.query).Placeholder(locales.QuickFind()).OnTextKey(func(k ui.TextKey) bool {
			switch {
			case k.Key == ui.KeyDown:
				move(1)
			case k.Key == ui.KeyUp:
				move(-1)
			case k.Key == ui.KeyEnter && k.Mods == 0:
				if i := index(); i >= 0 {
					q.choose(at.Peek())
				}
			default:
				return false
			}
			return true
		}).Label(locales.QuickFind()).AutoFocus().FocusRing(false).Style(s.Grow(1), s.Height(theme.Pt(theme.HeightLarge)), s.Background(s.Transparent), s.BorderWidth(0), s.Padding(0), theme.QuickBody, s.PlaceholderColor(theme.Secondary))
	})
	ui.Show(func() bool { return len(found.Get()) > 0 }, func() {
		list = ui.List(found, func(k whales.Whale) int64 { return k.ID }, q.row).Select(at).KeepFocus().SelectionColor(theme.Chosen).SelectionTextColor(theme.OnAccent).RowHeight(theme.JumpRow).
			RowLabel(func(k whales.Whale) string { return k.Name })
		rows := func() float32 { return float32(min(len(found.Get()), theme.QuickRows)) }
		list.RowStyle(s.Of(s.Radius(theme.QuickRadius-theme.QuickPad))).Label(locales.QuickSwitch()).Style(s.Width(s.Fill), s.Padding(0, theme.QuickPad, theme.QuickPad, theme.QuickPad),
			s.Height(func() s.Length { return s.Px(rows()*theme.JumpRow*theme.Ratio() + theme.QuickPad) }))
		ui.Effect(func() { list.RowHeight(theme.JumpRow * theme.Ratio()) })
	}, func() {
		ui.Text(locales.CommonNotFound()).Style(theme.Body, s.TextColor(theme.Secondary), s.Padding(0, theme.QuickPad, theme.LG, theme.QuickPad), s.TextAlign(s.Center), s.Width(s.Fill)).Role(ui.RoleStatus)
	})
}

// row 是一头鲸鱼：头像，名字，直接换过去的键。
func (q *Quick) row(k whales.Whale, row ui.ListRow) {
	ink := func(usual s.Color) func() s.Color {
		return func() s.Color {
			if row.Selected() {
				return theme.OnAccent
			}
			return usual
		}
	}
	row.Element().OnClick(func() { q.choose(k.ID) })
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, theme.SM), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
		whales.Still(k.Look, k.Name, func() whales.State { return k.State }, theme.FaceSmall)
		ui.Text(k.Name).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0), s.TextColor(ink(theme.Label)))
		if i := slices.IndexFunc(q.pod.Peek(), func(x whales.Whale) bool { return x.ID == k.ID }); i >= 0 && i < len(digitKeys) {
			ui.Text(ui.ShortcutText(ui.Cmd, digitKeys[i])).Style(theme.Note, s.Shrink(0), s.TextColor(ink(theme.Secondary)))
		}
	})
}
