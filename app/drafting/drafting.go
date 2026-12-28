// Package drafting 是鲸鱼写好、等你收下的技能：对话里的那张卡片。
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

// Cards 画草稿的卡片。
type Cards struct {
	lib   skills.Library
	known map[int64]skills.Draft // 看过的，按卡片的号记。定下来以后草稿就没了，卡片还要收起来的一会儿
}

// New 做一个。
func New(lib skills.Library) *Cards { return &Cards{lib: lib, known: map[int64]skills.Draft{}} }

// find 是一张卡片说的那份草稿，没有或者还没写好就没有。
func (d *Cards) find(r approvals.Request) (skills.Draft, bool) {
	if k, ok := d.known[r.ID]; ok {
		return k, true
	}
	all := d.lib.Drafts()
	i := slices.IndexFunc(all, func(x skills.Draft) bool { return x.ID == r.Skill && x.Phase == skills.Ready })
	if i < 0 {
		return skills.Draft{}, false
	}
	d.known[r.ID] = all[i]
	return all[i], true
}

// long 是做法多少个字就多半放不下。只在还没量出来的头一帧用，量出来以后照真的高度算。
const long = 160

// Card 画一份写好的草稿：什么时候用、怎么做，都看得见。要改就跟它说，它重写一份。
// 找不到草稿的照普通审批画。
func (d *Cards) Card(r approvals.Request, desk approvals.Desk, still func()) {
	k, ok := d.find(r)
	if !ok {
		approvals.RequestCard(r, desk, nil, false, still)
		return
	}
	title := locales.DraftTitleNew(k.Text.Title)
	if k.Improves != 0 {
		title = locales.DraftTitleOld(k.Text.Title)
	}
	kit.Card(func() {
		kit.Ask(kit.Skill, r.Title, title, nil)
		kit.Entry(theme.RowTall, func() {}, func() {
			kit.Two(func() { ui.Text(locales.DraftWhen()).Style(theme.Note) }, func() {
				ui.Text(k.Text.When).Style(theme.Body, theme.Passage)
			})
		})
		if k.Improves != 0 { // 改进的看改了哪里，新写的看写成什么样
			for i, c := range r.Changes {
				c.Before, c.After = ended(c.Before), ended(c.After)
				approvals.ChangePart(c, i == 0, still)
			}
		} else {
			method(k.Text.Body, still)
			for _, c := range r.Changes[min(1, len(r.Changes)):] {
				approvals.ChangePart(c, false, still)
			}
		}
		kit.Foot(func() {
			approvals.Later(r.ID, desk)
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

// method 是怎么做，照排好的样子给你看。太长的先露头几行。
func method(body string, still func()) {
	kit.Excerpt(ui.NewSignal(false), locales.DraftHow(), utf8.RuneCountInString(body) > long, theme.FoldHeight, still, func() {
		markdown.View(body, &markdown.Options{PreserveLineBreaks: true, Theme: theme.Markdown()}).Style(s.Width(s.Fill))
	})
}
