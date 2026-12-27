package memories

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Tidied 是一头鲸鱼的整理记录：什么时候自己整理过记忆，改了哪几条，不对的整批撤销。画在小窗口里。
func Tidied(panel ui.Element, whale int64, name string, book Book, now func() time.Time, done func()) {
	title := kit.Named(locales.CleanupTitle, name)
	panel.Label(title).Style(s.MaxHeight(s.Percent(theme.SheetShare)))
	all := kit.Follow(book.Watch, func() []Tidy { return book.Tidies(whale) })
	ui.Column().Style(s.Width(s.Fill), s.Gap(theme.XS)).Children(func() {
		ui.Text(title).Style(theme.Headline).Role(ui.RoleHeading)
		ui.Text(locales.CleanupDetail).Style(theme.Note, s.LineHeight(theme.LeadPassage))
	})
	ui.Show(func() bool { return len(all.Get()) > 0 }, func() {
		ui.ScrollView().Label(title).Style(s.Width(s.Fill), s.MaxHeight(theme.TidyHeight), s.MinHeight(0), s.Shrink(1), s.Gap(theme.LG)).Children(func() {
			ui.For(all, func(t Tidy) int64 { return t.ID }, func(t Tidy) { tidy(t, whale, book, now()) })
		})
	}, func() {
		ui.Text(locales.CleanupNone).Style(theme.Body, s.TextColor(theme.Secondary), s.Padding(theme.XL), s.TextAlign(s.Center), s.Width(s.Fill)).Role(ui.RoleStatus)
	})
	kit.Choices(func(big kit.Large) { big.Button(locales.CommonDone(), kit.Prominent, done).AutoFocus() })
}

// tidy 是一次整理。
func tidy(t Tidy, whale int64, book Book, now time.Time) {
	when := kit.DayTime(t.At, now)
	var more func()
	if len(t.Changes) > 0 {
		more = func() {
			kit.Button(locales.CleanupUndo(), kit.Quiet, func() { kit.Tell(locales.ChatNotUndone(), book.UndoTidy(whale, t.ID)) }).Label(locales.CleanupUndoOf(kit.DayCase(t.At, now), kit.Day(t.At, now), kit.Clock(t.At)))
		}
	}
	under := ""
	if t.Note != "" {
		under = locales.CleanupNote(t.Note)
	}
	kit.GroupWith(when, under, more, func() {
		switch {
		case !t.Done:
			kit.Fact("exclamationmark.circle", locales.CleanupFailed(), locales.CleanupFailedDetail(), nil)
			return
		case len(t.Changes) == 0:
			kit.Still(theme.Row, func() { ui.Text(locales.CleanupNothing).Style(theme.Body, s.TextColor(theme.Secondary)) })
			return
		}
		for i, c := range t.Changes {
			if i > 0 {
				kit.Rule(theme.Lead)
			}
			switch {
			case c.Gone:
				kit.Fact("minus.circle", c.Text, locales.CleanupForgot(), nil)
			case c.Was != "":
				kit.Fact("arrow.triangle.2.circlepath", c.Text, locales.CleanupWas(c.Was), nil)
			default:
				kit.Fact("plus.circle", c.Text, locales.CleanupAdded(), nil)
			}
		}
	})
}
