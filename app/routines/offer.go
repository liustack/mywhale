package routines

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// OfferStatus 是一条建议怎么样了。取值和 routine 包一致。
type OfferStatus string

const (
	OfferOpen     OfferStatus = "open"
	OfferTaken    OfferStatus = "taken"
	OfferDeclined OfferStatus = "declined"
)

// Offer 是鲸鱼建议设成自动化的一件事。只是一句话，你收下之前什么都没有设。
type Offer struct {
	ID    int64
	Whale int64
	Spec  Spec
	When  string // 什么时候，和列表里写的一样
	// Outside 是它建议的那一回合读过网页或外来的文件。
	Outside bool
	Status  OfferStatus
}

// Card 画一条建议：做什么，什么时候，要不要。它不耽误谁，所以没有橙的，两颗按钮一样轻。
// 点「设成自动化…」打开新建的那张表，照它说的填好，你存了才算。
func (d *Desk) Card(o Offer, fresh bool) {
	switch o.Status {
	case OfferTaken:
		kit.Outcome("", fresh, locales.OfferTaken(), o.Spec.Title, func() {})
		return
	case OfferDeclined:
		kit.Outcome("xmark.circle.fill", fresh, locales.OfferDeclined(), o.Spec.Title, func() {})
		return
	}
	title, words := locales.OfferTitle(o.Spec.Title), o.Spec.Prompt
	if o.Spec.Remind != "" {
		words = o.Spec.Remind
	}
	kit.Card(func() {
		kit.Head(kit.Routine, title, nil)
		kit.Entry(theme.RowTall, func() {}, func() {
			kit.Two(func() { ui.Text(words).Style(theme.Body, theme.Passage, s.MaxLines(offerLines)) },
				func() { ui.Text(o.When).Style(theme.Note, theme.Figures) })
		})
		if o.Outside {
			kit.Entry(theme.Row, func() {}, func() { kit.Plainly(locales.GoalReadOutside) })
		}
		kit.Foot(func() {
			kit.Button(locales.OfferDecline(), kit.Plain, func() { kit.Tell(locales.CommonFailed(), d.Book.Decline(o.ID)) })
			kit.Button(locales.OfferTake(), kit.Plain, func() { d.Take(o) })
		})
	}).Role(ui.RoleGroup).Label(title)
}

// offerLines 是卡片上做什么那一段最多几行，全文在点开的表里。
const offerLines = 4

// Take 照一条建议新建一件，先填好，你改过再存。
func (d *Desk) Take(o Offer) {
	d.start(Routine{Whale: o.Whale, Spec: o.Spec}, false)
	d.offer = o.ID
}
