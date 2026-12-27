package skills

import (
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// At 是打开技能窗口时停在哪：一个技能，或者弹出表单新写一个。都没说就停在上次那个。
type At struct {
	ID  int64
	New bool
}

// Cupboard 是技能窗口里的东西：左边一列技能，右边是选中那个的全文、谁能用，新写一个或者改一个。
// 它比窗口长命，写到一半关了窗口，再打开还在写。
type Cupboard struct {
	lib   Library
	pod   func() []whales.Whale
	now   func() time.Time
	query *ui.Signal[string]
	at    *ui.Signal[int64]
	pen   *pen
	beat  kit.Beat
}

// NewCupboard 做一个。pick 打开系统的选文件窗口，不是在真窗口里就是 nil。
func NewCupboard(lib Library, pod func() []whales.Whale, now func() time.Time, pick func() []string) *Cupboard {
	return &Cupboard{lib: lib, pod: pod, now: now, query: ui.NewSignal(""), at: ui.NewSignal[int64](0), pen: newPen(lib, pick), beat: kit.NewBeat()}
}

// all、uses 同 Library 里的，绑定里读会跟着变。
func (b *Cupboard) all() []Skill        { b.beat.Heed(); return b.lib.Skills() }
func (b *Cupboard) uses(id int64) []Use { b.beat.Heed(); return b.lib.Uses(id) }

// Show 停在一个技能上，或者弹出表单。正搜着别的就先清掉，左边才看得见它。
func (b *Cupboard) Show(at At) {
	if at.ID != 0 {
		b.query.Set("")
		b.at.Set(at.ID)
	}
	if at.New {
		b.pen.fresh()
	}
}

// View 画整个窗口的内容。
func (b *Cupboard) View() {
	b.beat.Follow(b.lib.Watch)
	ids := func(all []Skill) []int64 {
		out := make([]int64, len(all))
		for i, k := range all {
			out[i] = k.ID
		}
		return out
	}
	kit.Shelf{
		Label: locales.SettingsSkills, At: b.at, High: theme.RowTall,
		All:  func() []int64 { return ids(b.all()) },
		Rows: func() []int64 { b.beat.Heed(); return ids(b.lib.Search(b.query.Get())) },
		Look: func(id int64) kit.ShelfLook {
			k, _ := b.find(id)
			l := kit.ShelfLook{Title: k.Title, Under: k.When}
			if len(b.missed(id)) > 0 {
				l.State = kit.NotInForce()
			}
			return l
		},
		Menu: func(id int64, m *ui.Menu) {
			m.Item(locales.CommonEdit()).Icon(kit.MenuIcon("pencil")).OnClick(func() { b.pen.edit(id) })
			m.Item(locales.SkillsDelete()).Icon(kit.MenuIcon("trash")).Danger().OnClick(func() { b.drop(id) })
		},
		Query: b.query, Find: locales.SkillsSearch, Lost: func() string { return locales.SkillsSearchNone(kit.Fold(b.query.Get(), 20)) },
		New: locales.SkillsNew, Fresh: b.pen.fresh,
		Action: func(id int64) { kit.Button(locales.CommonEdit(), kit.Plain, func() { b.pen.edit(id) }) },
		Page:   b.open,
		Blank: func() {
			kit.Blank("book.closed", locales.SkillsNone(), locales.SkillsNoneDetail(), func() {
				kit.Button(locales.SkillsNew(), kit.Prominent, b.pen.fresh)
			})
		},
	}.View()
	b.pen.dialog(func(id int64) { b.Show(At{ID: id}) })
}

func (b *Cupboard) find(id int64) (Skill, bool) {
	all := b.all()
	if i := slices.IndexFunc(all, func(k Skill) bool { return k.ID == id }); i >= 0 {
		return all[i], true
	}
	return Skill{}, false
}

// missed 是开着它却没拿到的那几头。归档了的不算，它们这会儿用不着。
func (b *Cupboard) missed(id int64) (out []int64) {
	pod := b.pod()
	for _, u := range b.uses(id) {
		if u.State == Failed && slices.ContainsFunc(pod, func(k whales.Whale) bool { return k.ID == u.Whale }) {
			out = append(out, u.Whale)
		}
	}
	return out
}

func (b *Cupboard) use(id, whale int64) Use {
	all := b.uses(id)
	if i := slices.IndexFunc(all, func(u Use) bool { return u.Whale == whale }); i >= 0 {
		return all[i]
	}
	return Use{Skill: id, Whale: whale, State: Off}
}

// open 是一个技能：没生效的先说，再是什么时候用、谁能用、怎么做、随带的文件。
func (b *Cupboard) open(id int64) {
	k := func() Skill { k, _ := b.find(id); return k }
	kit.Leaf(ui.NewScrollState(), locales.SettingsSkills(), func() {
		ui.Show(func() bool { return len(b.missed(id)) > 0 }, func() {
			kit.Group("", "", func() {
				kit.Rows(func() []int64 { return b.missed(id) }, theme.MD, func(whale int64) {
					kit.Still(theme.Row, func() {
						ui.Text(func() string { return kit.Named(locales.SkillsNotFor, whales.Named(whale, b.pod())) }).Style(theme.Body, s.MinWidth(0))
					})
					kit.Explained(theme.MD, func() kit.Mark {
						u := b.use(id, whale)
						return kit.Mark{Why: u.Why, Raw: u.Detail, Fix: locales.CommonTryAgain(), Do: func() {
							kit.Tell(locales.CommonFailed(), b.lib.SetForWhale(id, whale, true))
						}}
					})
				})
			})
		})
		kit.Group(locales.SkillsWhen(), locales.SkillsWhenDetail(), func() {
			kit.Still(theme.Row, func() {
				ui.Text(func() string { return k().When }).Style(theme.Body, theme.Passage, s.MinWidth(0)).Selectable()
			})
		})
		kit.Group("", "", whales.Access{
			All: b.pod, Everyone: func() bool { return k().Everyone }, SetEveryone: func(on bool) error { return b.lib.SetForEveryone(id, on) },
			On: func(whale int64) bool { return b.use(id, whale).State != Off }, Set: func(whale int64, on bool) error { return b.lib.SetForWhale(id, whale, on) },
			Waiting: func() []string {
				return whales.Names(b.pod(), func(whale int64) bool { return b.use(id, whale).State == Waiting })
			},
		}.Row)
		// 全文另外读，改过了再读一遍。
		ui.DynamicOn(func() time.Time { return k().Changed }, func(at time.Time) {
			t, err := b.lib.Text(id)
			if err != nil {
				kit.Group(locales.SkillsHow(), "", func() { kit.Fact("exclamationmark.circle", locales.SkillsUnreadable(), err.Error(), nil) })
				return
			}
			kit.Group(locales.SkillsHow(), locales.SkillsHowDetail(kit.DayCase(at, b.now()), kit.Day(at, b.now()), t.Name), func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(theme.MD)).Children(func() {
					markdown.View(t.Body, &markdown.Options{Theme: theme.Markdown()}).Style(s.Width(s.Fill))
				})
			})
			if len(t.Files) > 0 {
				kit.Group(locales.SkillsFiles(), "", func() {
					for i, f := range t.Files {
						if i > 0 {
							kit.Rule(theme.Lead)
						}
						attached(f, nil)
					}
				})
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			kit.Button(locales.SkillsDelete(), kit.Plain, func() { b.drop(id) })
		})
	})
}

// attached 是随带的一个文件，drop 不是 nil 就能去掉。
func attached(f File, drop func()) {
	kit.Entry(theme.Row, func() { kit.Icon("doc", theme.IconRow, theme.Label) }, func() {
		ui.Text(f.Path).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0)).TruncateMiddle()
		ui.Text(kit.Bytes(int64(len(f.Content)))).Style(theme.Note, theme.Figures, s.Shrink(0))
		if drop != nil {
			kit.Button(locales.SkillsFileRemove(), kit.Plain, drop).Label(locales.SkillsFileRemoveNamed(f.Path))
		}
	})
}

// drop 删一个技能，能撤销：撤销就是照原样再存一个，开给谁也照原样。
func (b *Cupboard) drop(id int64) {
	c := ui.Current()
	k := ui.Untrack(func() Skill { k, _ := b.find(id); return k })
	t, err := b.lib.Text(id)
	if err != nil {
		kit.Tell(locales.CommonNotDeleted(), err)
		return
	}
	uses := slices.Clone(b.lib.Uses(id))
	if err := b.lib.Delete(id); err != nil {
		kit.Tell(locales.CommonNotDeleted(), err)
		return
	}
	c.ToastAction(locales.CommonDeleted(k.Title), locales.CommonUndo(), func() {
		back, err := b.lib.Create(t, k.Everyone)
		if err != nil {
			kit.Tell(locales.CommonNotRestored(), err)
			return
		}
		for _, u := range uses {
			if u.Own {
				kit.Tell(locales.CommonNotRestored(), b.lib.SetForWhale(back, u.Whale, u.State != Off))
			}
		}
		b.Show(At{ID: back})
	})
}

func blank(text string) bool { return strings.TrimSpace(text) == "" }
