package chat

import (
	"cmp"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// handoff 是鲸鱼之间的交接，一行说清谁把什么交给了谁。整行点一下去看那头，头像和名字点一下看一眼那头。
// 接的那头，你给交出的那头的文件摆在这一行底下。
func (v *Stage) handoff(t *Thread, entry int64, h Handover) {
	from, to := v.Whale(h.From), v.Whale(h.To)
	from.Name, to.Name = cmp.Or(from.Name, h.FromName), cmp.Or(to.Name, h.ToName) // 后来删了的也叫得出名字
	if h.Forward {
		v.forwarded(t, entry, h, from, to)
		return
	}
	icon, before, after, other, label := kit.HandOut, locales.HandoffTo(), "", to, locales.HandoffLabel
	if h.To == t.Whale {
		icon, before, after, other = kit.HandIn, "", locales.HandoffFrom(), from
	}
	if h.Back {
		after, label = locales.HandoffBack(), locales.HandoffLabelBack
	}
	if h.What == "" || !h.Back && h.Status == HandoverFailed {
		h.What = strings.TrimSpace(locales.HandoffFailed(h.What, h.Reason))
	}
	_, colon := around(locales.HandoffLead)
	if h.To == t.Whale && len(h.Files) > 0 {
		ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
			v.handedOver(label(from.Name, to.Name, h.What), other, icon, before, after, colon, h.What)
			ui.Column().Style(s.Width(s.Fill), s.Align(s.End)).Children(func() { v.attached(t, h.Files) })
		})
		return
	}
	v.handedOver(label(from.Name, to.Name, h.What), other, icon, before, after, colon, h.What)
}

// handedOver 是交接的那一行。
func (v *Stage) handedOver(label string, other whales.Whale, icon, before, after, colon, what string) {
	v.named(label, other, func() {
		kit.Icon(icon, theme.IconRow, theme.Secondary)
		if before != "" {
			ui.Text(before).Style(quiet, s.Shrink(0))
		}
	}, func() {
		if after != "" {
			ui.Text(locales.HandoffLead(after)).Style(quiet, s.Shrink(0))
		} else {
			ui.Text(colon).Style(quiet, s.Shrink(0))
		}
		ui.Text(what).Style(quiet, theme.OneLine)
	})
}

// named 是对话里写着另一头鲸鱼的一行。整行是一颗按钮，点了去那头，悬停时整行一层淡底。头像和名字是并排的另一颗，
// 画成一小块（见 whales.Peeks.Face），点了弹出那头的概览：它不套在整行那颗里面，只是盖在整行留给它的那一块上，
// 读屏分开念。指针在小块上时只有小块变亮，整行不亮，看得出是两样东西。这一行上右键也能看一眼。
// lead 是头像前面的，rest 是后面的，末尾是去别处的箭头。
func (v *Stage) named(label string, other whales.Whale, lead, rest func()) {
	var peek func()
	line := ui.Box().Style(s.AlignSelf(s.Start), s.MaxWidth(s.Fill), s.Margin(0, 0, 0, -theme.SM))
	line.Children(func() {
		ui.ButtonBase().Label(label).OnClick(func() { v.Visit(other.ID) }).
			Style(s.Position(s.Absolute), s.Insets(0), s.Radius(theme.RadiusControl), s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Held)))
		ui.Row().PassThrough(true).Style(s.Gap(theme.SM), s.Height(theme.Pt(theme.HeightRegular)), s.Padding(0, theme.SM), s.Align(s.Center), s.MaxWidth(s.Fill)).Children(func() {
			ui.Row().IgnoreInput(true).Style(s.Gap(theme.SM), s.Align(s.Center), s.Shrink(0)).Children(lead)
			peek = v.Peeks.Face(other.ID, other.Look, other.Name, theme.FaceText, quiet)
			ui.Row().IgnoreInput(true).Style(s.Gap(theme.SM), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				rest()
				kit.Arrow()
			})
		})
	})
	if v.Peeks != nil {
		line.ContextMenu(v.Peeks.Menu(func() { peek() }))
	}
}

// forwarded 是转发。转去的那头一行写从哪头转发来，底下是你的原话，和你在这里说的一样。
// 说的那头是一张回复卡，见 replyCard。以前的转发没有卡片，还是一行「已转发到」。
// 没转发成的没有这一行，鲸鱼自己说为什么。
// 新鲸鱼开工的那段开头也走这里：提议的那头写「已交给」，新的那头写是谁替你写的开头，底下是那头鲸鱼的话，不画成你的。
func (v *Stage) forwarded(t *Thread, entry int64, h Handover, from, to whales.Whale) {
	here := t.Whale
	if h.Reply != nil && h.From == here && !h.Opening {
		v.replyCard(t, entry, h, to)
		return
	}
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
		v.named(label, other, func() {
			kit.Icon(icon, theme.IconRow, theme.Secondary)
			if before != "" {
				ui.Text(before).Style(quiet, s.Shrink(0))
			}
		}, func() {
			if after != "" {
				ui.Text(after).Style(quiet, s.Shrink(0))
			}
		})
		switch {
		case h.To == here && h.Opening:
			ui.Text(h.What).Style(theme.Body, s.TextColor(theme.Secondary), s.Width(s.Fill)).Selectable()
			if len(h.Files) > 0 { // 你给提议的那头的，跟过来了
				ui.Column().Style(s.Width(s.Fill), s.Align(s.End)).Children(func() { v.attached(t, h.Files) })
			}
		case h.To == here:
			ui.Column().Style(s.Width(s.Fill), s.Align(s.End), s.Gap(theme.SM)).Children(func() {
				ui.Text(h.What).Style(bubble).Selectable()
				if len(h.Files) > 0 { // 你和原话一起给的，跟过来了
					v.attached(t, h.Files)
				}
			})
		}
	})
}

// replyCard 是你在这里说的话转发出去以后，那头的回答回到这里的那张卡片。它就是「已转发到」那一行，同一件事只占一处：
// 头上写转发到了谁，右端「去那边」。底下是那头此刻的样子：在回，要你定的那一件（点了去「需要你的」），
// 回答的开头几行（能展开），没回成、归档了、删了照实写。再底下一格回一句，直接送到那头，不经过这头鲸鱼。
// 回答只在那头的对话里，这里是引擎现读的，下一次的回答原地换掉这一次的。
func (v *Stage) replyCard(t *Thread, entry int64, h Handover, to whales.Whale) {
	r := *h.Reply
	find := func() whales.Whale { // 删了、归档了，跟着变
		if v.Roster != nil {
			return v.Roster.Find(h.To)
		}
		return v.Whale(h.To)
	}
	gone := func() bool { return r.Gone || find().ID == 0 }
	name := to.Name
	before, _ := around(locales.ForwardTo)
	said := func() string {
		switch {
		case gone():
			return kit.Named(locales.ReplyGone, name)
		case r.State == ReplyGiven:
			return r.Text
		case r.State == ReplyNone:
			return locales.ReplyNone(r.Why)
		}
		return kit.Named(locales.ReplyComing, name)
	}
	kit.Card(func() {
		kit.Entry(theme.RowHead, func() { kit.Icon(kit.HandOut, theme.IconHead, theme.Secondary) }, func() {
			var peek func()
			head := ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center), s.Grow(1), s.MinWidth(0))
			if v.Peeks != nil {
				head.ContextMenu(v.Peeks.Menu(func() { peek() }))
			}
			head.Children(func() {
				ui.Text(before).Style(theme.Headline, s.Shrink(0))
				peek = v.Peeks.Face(h.To, to.Look, name, theme.FaceText, theme.Headline)
			})
			ui.Show(func() bool { return !gone() }, func() {
				kit.Button(locales.ReplyGoThere(), kit.Plain, func() { v.Visit(h.To) }).Label(kit.Named(locales.ReplyGoThereLabel, name))
			})
		})
		ui.Show(gone, func() {
			kit.Entry(theme.Row, func() {}, func() { kit.Plainly(kit.Named(locales.ReplyGone, name)) })
		}, func() {
			ui.Show(func() bool { return find().Archived }, func() {
				kit.Entry(theme.Row, func() {}, func() { kit.Plainly(kit.Named(locales.ReplyArchived, name)) })
			})
			switch r.State { // 在回、没回成写在上面一行，上一次的回答照旧露在底下，回完再换，少跳一下
			case ReplyNone:
				kit.Entry(theme.Row, func() {}, func() { kit.Plainly(locales.ReplyNone(r.Why)) })
			case ReplyComing:
				v.coming(h.To, name)
			}
			if r.Text != "" {
				v.answered(r.Text)
			}
			approvals.ReplyLine(kit.Named(locales.ReplyField, name), func(text string) bool {
				err := t.src.ReplyOnCard(t.Whale, entry, Draft{Text: text})
				kit.Tell(locales.ChatUnsent(), err)
				return err == nil
			})
		})
	}).Role(ui.RoleGroup).Label(func() string { return kit.Named(func(n string) string { return locales.ReplyLabel(n, said()) }, name) })
}

// coming 是那头还在回：它那一轮有要你定的，写是哪一件，点了去「需要你的」里定。不然就是在回，前面转着。
func (v *Stage) coming(whale int64, name string) {
	asks := func() (string, func()) {
		if v.Asks == nil {
			return "", nil
		}
		return v.Asks(whale)
	}
	ui.Show(func() bool { what, _ := asks(); return what != "" }, func() {
		what := func() string { w, _ := asks(); return w }
		kit.EntryButton(theme.Row, what(), func() {
			if _, settle := asks(); settle != nil {
				settle()
			}
		}, func() {}, func() {
			ui.Text(what).Style(theme.Body, s.Grow(1), s.MinWidth(0), theme.OneLine)
			kit.Arrow()
		})
	}, func() {
		kit.Entry(theme.Row, func() {}, func() {
			ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center)).Role(ui.RoleStatus).Children(func() {
				kit.Busy(theme.SpinSmall)
				ui.Text(kit.Named(locales.ReplyComing, name)).Style(theme.Body, s.TextColor(theme.Secondary))
			})
		})
	})
}

// answered 是那头的回答：收着时是开头几行字，多的截掉，点「展开」就地摊开成排好版的全文。
func (v *Stage) answered(text string) {
	open := ui.NewSignal(false)
	ui.Column().Style(s.Width(s.Fill), s.Padding(0, theme.MD, theme.XS, theme.Lead)).Children(func() {
		var cut ui.Reader[bool]
		ui.Show(open.Get, func() {
			markdown.View(text, &markdown.Options{Theme: theme.Markdown()}).Style(s.Width(s.Fill)).Selectable()
		}, func() {
			first := ui.Text(flat(text)).Style(theme.Body, theme.Passage, s.Width(s.Fill), s.MaxLines(theme.ReplyLines))
			cut = first.Truncated()
		})
		ui.Show(func() bool { return open.Get() || cut != nil && cut.Get() }, func() {
			words := func() string {
				if open.Get() {
					return locales.CommonLess()
				}
				return locales.ReplyMore()
			}
			ui.ButtonBase().Expanded(open).Label(words).OnClick(func() { open.Set(!open.Peek()) }).
				Style(s.Gap(theme.XS), s.Align(s.Center), s.AlignSelf(s.Start), s.Height(theme.Pt(theme.HeightRegular)), s.Pressed(s.Opacity(theme.Dimmed))).Children(func() {
				kit.Chevron(open.Get)
				ui.Text(words).Style(theme.Body, s.TextColor(theme.Secondary))
			})
		})
	})
}

// Glimpse 是一句回答露出来的开头几行，多的截掉，整块点了去对话里看全。label 是读屏念的，text 跟着它往外写变。
func Glimpse(label, text func() string, open func()) {
	kit.Card(func() {
		kit.EntryButton(theme.Row, ui.Untrack(label), open, func() { kit.Icon(kit.SymVisit, theme.IconRow, theme.Secondary) }, func() {
			ui.Text(func() string { return flat(text()) }).Style(theme.Body, theme.Passage, s.Grow(1), s.MinWidth(0), s.MaxLines(theme.ReplyLines))
			kit.Arrow()
		}).Label(label)
	})
}

// flat 是收着时那几行：段落挨着排，去掉加粗和代码的记号，不留空行。
func flat(text string) string {
	var lines []string
	for _, l := range strings.Split(strings.NewReplacer("**", "", "`", "").Replace(text), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}
