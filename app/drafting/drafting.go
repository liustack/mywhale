// Package drafting 把对话里的一段做法存成技能：挑哪一段，看鲸鱼写成什么样，改了再收下。
package drafting

import (
	"slices"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Turn 是你说过的一句，存技能时从它开始算。
type Turn struct {
	Entry int64
	Text  string
}

// Desk 管存技能的几个小窗口和草稿卡片。它也收审批的决定：批准一份改过的草稿，收下的是改过的样子。
type Desk struct {
	approvals.Desk
	lib skills.Library

	asking, fixing *ui.Signal[bool]
	ask            struct {
		whale, to int64
		turns     []Turn
		hint      string
	}
	fix   *draft
	known map[int64]*draft // 看过的草稿，按卡片的号记。改过的字在这次开着应用时都还在
}

// draft 是一份等你收下的技能，和你在上面改了什么。
type draft struct {
	id, improves int64
	text         *ui.Signal[skills.Text]
	everyone     *ui.Signal[bool]
	edited       *ui.Signal[bool]
}

// New 做一个，别的审批照旧交给 desk。
func New(desk approvals.Desk, lib skills.Library) *Desk {
	return &Desk{Desk: desk, lib: lib, asking: ui.NewSignal(false), fixing: ui.NewSignal(false), known: map[int64]*draft{}}
}

// Approve 批准一张。是看过的技能草稿，就照你改过的样子收下。
func (d *Desk) Approve(id int64) error {
	if k := d.known[id]; k != nil {
		return d.lib.Accept(k.id, k.text.Peek(), k.everyone.Peek())
	}
	return d.Desk.Approve(id)
}

// Learn 问清从哪句开始、有什么要交代的，再让鲸鱼去写。turns 是到 to 为止你说过的话，新的在前。
// hint 是先替你填上的要点。
func (d *Desk) Learn(whale, to int64, turns []Turn, hint string) {
	if len(turns) == 0 {
		turns = []Turn{{Entry: to}}
	}
	d.ask.whale, d.ask.to, d.ask.turns, d.ask.hint = whale, to, turns, hint
	d.asking.Set(true)
}

// Asking 说是不是正有一个开着。
func (d *Desk) Asking() bool { return d.asking.Get() || d.fixing.Get() }

// Dialogs 是这两个小窗口，挂在主窗口上。
func (d *Desk) Dialogs() {
	kit.Dialog(d.asking, theme.EditorWidth, d.askForm)
	kit.Dialog(d.fixing, theme.EditorWidth, d.fixForm)
}

func (d *Desk) askForm(panel ui.Element) {
	heading := locales.DraftHeading()
	panel.Label(heading)
	a := d.ask
	from, hint, improves, wrong := ui.NewSignal(a.turns[0].Entry), ui.NewSignal(a.hint), ui.NewSignal[int64](0), ui.NewSignal("")
	all := d.lib.Skills()
	turn := func(id int64) string {
		i := slices.IndexFunc(a.turns, func(t Turn) bool { return t.Entry == id })
		if text := a.turns[max(i, 0)].Text; text != "" {
			return locales.Quoted(fold(text, 22))
		}
		return locales.DraftFromOnly()
	}
	into := func(id int64) string {
		if i := slices.IndexFunc(all, func(k skills.Skill) bool { return k.ID == id }); i >= 0 {
			return locales.DraftIntoOld(all[i].Title)
		}
		return locales.DraftIntoNew()
	}
	write := func() {
		if err := d.lib.Ask(a.whale, from.Peek(), a.to, strings.TrimSpace(hint.Peek()), improves.Peek()); err != nil {
			wrong.Set(err.Error())
			return
		}
		d.asking.Set(false)
	}
	ui.Text(heading).Style(theme.Headline).Role(ui.RoleHeading)
	kit.Fields(panel, heading, func() {
		kit.Slot(locales.DraftFrom(), "", func() {
			kit.PopUp(locales.DraftFrom(), func() string { return turn(from.Get()) }, func(m *ui.Menu) {
				for _, t := range a.turns {
					kit.Pick(m, turn(t.Entry), from.Peek() == t.Entry, func() { from.Set(t.Entry) })
				}
			})
		})
		kit.Slot(locales.DraftPoint(), "", func() {
			kit.Field(hint, locales.DraftPointHint()).OnSubmit(write).Label(locales.DraftPoint()).AutoFocus().Style(s.Width(s.Fill))
		})
		if len(all) > 0 {
			kit.Slot(locales.DraftInto(), "", func() {
				kit.PopUp(locales.DraftInto(), func() string { return into(improves.Get()) }, func(m *ui.Menu) {
					kit.Pick(m, into(0), improves.Peek() == 0, func() { improves.Set(0) })
					m.Separator()
					for _, k := range all {
						kit.Pick(m, into(k.ID), improves.Peek() == k.ID, func() { improves.Set(k.ID) })
					}
				})
			})
		}
	})
	kit.Wrong(wrong)
	kit.Choices(func(big kit.Large) {
		big.Button(locales.CommonCancel(), kit.Plain, func() { d.asking.Set(false) })
		big.Button(locales.DraftWrite(), kit.Prominent, write)
	})
}

func fold(text string, n int) string {
	text = strings.NewReplacer("**", "", "`", "").Replace(text)
	return kit.Fold(text, n)
}

// find 是一张卡片说的那份草稿，没有或者还没写好就是 nil。
func (d *Desk) find(r approvals.Request) *draft {
	if k := d.known[r.ID]; k != nil {
		return k
	}
	all := d.lib.Drafts()
	i := slices.IndexFunc(all, func(x skills.Draft) bool { return x.ID == r.Skill && x.Phase == skills.Ready })
	if i < 0 {
		return nil
	}
	everyone := false
	if x := all[i]; x.Improves != 0 { // 改进已有的，谁能用照原来的
		everyone = slices.ContainsFunc(d.lib.Skills(), func(k skills.Skill) bool { return k.ID == x.Improves && k.Everyone })
	}
	k := &draft{id: all[i].ID, improves: all[i].Improves, text: ui.NewSignalFunc(all[i].Text, nil), everyone: ui.NewSignal(everyone), edited: ui.NewSignal(false)}
	d.known[r.ID] = k
	return k
}

// long 是做法多少个字就先收着，只露头几行。
const long = 160

// Card 画一份写好的草稿：什么时候用、怎么做，都看得见。能改了再收下。
// 找不到草稿的照普通审批画。
func (d *Desk) Card(r approvals.Request, desk approvals.Desk, still func()) {
	k := d.find(r)
	if k == nil {
		approvals.RequestCard(r, desk, false, still)
		return
	}
	title := func() string {
		if k.improves != 0 {
			return locales.DraftTitleOld(k.text.Get().Title)
		}
		return locales.DraftTitleNew(k.text.Get().Title)
	}
	kit.Card(func() {
		kit.Ask(kit.Skill, r.Title, title, func() {
			ui.Show(k.edited, func() { ui.Text(locales.DraftEdited()).Style(theme.Note, s.Shrink(0)) })
		})
		kit.Rule(theme.Lead)
		kit.Entry(theme.RowTall, func() {}, func() {
			kit.Two(func() { ui.Text(locales.DraftWhen()).Style(theme.Note) }, func() {
				ui.Text(func() string { return k.text.Get().When }).Style(theme.Body, theme.Passage)
			})
		})
		if k.improves != 0 { // 改进的看改了哪里，新写的看写成什么样
			for i, c := range r.Changes {
				kit.Rule(theme.Lead)
				ui.DynamicOn(func() string { return k.text.Get().Body }, func(body string) {
					if i == 0 {
						c.After = body
					}
					c.Before, c.After = ended(c.Before), ended(c.After)
					approvals.ChangePart(c, i == 0, still)
				})
			}
		} else {
			kit.Rule(theme.Lead)
			ui.DynamicOn(func() string { return k.text.Get().Body }, func(body string) { method(body, still) })
			for _, c := range r.Changes[min(1, len(r.Changes)):] {
				kit.Rule(theme.Lead)
				approvals.ChangePart(c, false, still)
			}
			kit.Rule(theme.Lead)
			kit.EntryCheck(theme.Row, locales.DraftEveryone(), k.everyone, func() {}, func() { ui.Text(locales.DraftEveryone()).Style(theme.Body, s.Grow(1)) })
		}
		kit.Rule(theme.Lead)
		kit.Foot(func() {
			kit.Button(locales.CommonEdit(), kit.Plain, func() { d.fix = k; d.fixing.Set(true) })
			ui.Spacer()
			kit.Button(locales.DraftDiscard(), kit.Plain, func() { kit.Tell(locales.CommonFailed(), desk.Deny(r.ID)) })
			kit.Button(locales.DraftKeep(), kit.Prominent, func() { kit.Tell(locales.CommonFailed(), desk.Approve(r.ID)) })
		})
	}).Role(ui.RoleGroup).Label(locales.DraftLabel(r.Title))
}

// ended 让一段话以换行收尾，不然改动里会多出一句和内容无关的提醒。
func ended(text string) string {
	if text == "" || strings.HasSuffix(text, "\n") {
		return text
	}
	return text + "\n"
}

// method 是怎么做，照排好的样子给你看。太长的先收着，点一下全展开。
func method(body string, still func()) {
	more := ui.NewSignal(utf8.RuneCountInString(body) <= long)
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Padding(theme.MD, theme.MD, theme.MD, 0), s.PaddingLeft(kit.Start(theme.Lead))).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Position(s.Relative), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
			if more.Get() {
				return s.Of()
			}
			return s.MaxHeight(theme.Pt(theme.FoldHeight))
		})).Children(func() {
			markdown.View(body, &markdown.Options{PreserveLineBreaks: true, Theme: theme.Markdown()}).Style(s.Width(s.Fill))
			ui.Show(func() bool { return !more.Get() }, func() { kit.EdgeOn(func() float32 { return 0 }, true, func() s.Color { return theme.Group }) })
		})
		ui.Show(func() bool { return !more.Get() }, func() {
			kit.Button(locales.DraftShowAll(), kit.Quiet, func() { still(); more.Set(true) }).Style(s.AlignSelf(s.Start))
		})
	})
}

func (d *Desk) fixForm(panel ui.Element) {
	k := d.fix
	was := k.text.Peek()
	heading := locales.CommonEditTitle(was.Title)
	panel.Label(heading)
	title, when, body := ui.NewSignal(was.Title), ui.NewSignal(was.When), ui.NewSignal(was.Body)
	full := func() bool {
		for _, x := range []*ui.Signal[string]{title, when, body} {
			if strings.TrimSpace(x.Get()) == "" {
				return false
			}
		}
		return true
	}
	save := func() {
		if !ui.Untrack(full) {
			return
		}
		now := was
		now.Title, now.When, now.Body = strings.TrimSpace(title.Peek()), strings.TrimSpace(when.Peek()), strings.TrimSpace(body.Peek())
		if now.Title != was.Title || now.When != was.When || now.Body != was.Body {
			k.text.Set(now)
			k.edited.Set(true)
		}
		d.fixing.Set(false)
	}
	ui.Text(heading).Style(theme.Headline).Role(ui.RoleHeading)
	kit.Fields(panel, heading, func() {
		kit.Slot(locales.CommonFieldName(), "", func() {
			kit.Field(title, locales.DraftNameHint()).Label(locales.CommonFieldName()).AutoFocus().Style(s.Width(s.Fill))
		})
		kit.Slot(locales.DraftWhenField(), locales.SkillsWhenDetail(), func() {
			kit.Area(when, locales.DraftWhenHint(), theme.AreaShort).Label(locales.DraftWhenField())
		})
		kit.Slot(locales.DraftHow(), files(len(was.Files)), func() { kit.Area(body, locales.DraftHowHint(), theme.AreaTall).Label(locales.DraftHow()) })
	})
	kit.Choices(func(big kit.Large) {
		big.Button(locales.CommonCancel(), kit.Plain, func() { d.fixing.Set(false) })
		big.Button(locales.CommonSave(), kit.Prominent, save).Disabled(func() bool { return !full() })
	})
	ui.Shortcut(ui.Cmd, ui.KeyEnter, save)
}

func files(n int) string {
	if n == 0 {
		return ""
	}
	return locales.DraftFiles(n)
}
