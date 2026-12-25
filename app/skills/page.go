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

// Cupboard 是设置里的技能库：一列技能，点进去看全文、开给哪些鲸鱼，新写一个或者改一个。
// 它比窗口长命，写到一半关了窗口，再打开还在写。
type Cupboard struct {
	lib  Library
	pod  func() []whales.Whale
	now  func() time.Time
	pick func() []string

	query     *ui.Signal[string]
	at        *ui.Signal[int64] // 正看着哪一个，0 是在列表
	last      int64             // 刚从哪一个退回来，焦点回到它那一行
	list, one *ui.ScrollState
	pen       *pen
	beat      kit.Beat
}

// NewCupboard 做一个。pick 打开系统的选文件窗口，不是在真窗口里就是 nil。
func NewCupboard(lib Library, pod func() []whales.Whale, now func() time.Time, pick func() []string) *Cupboard {
	return &Cupboard{lib: lib, pod: pod, now: now, pick: pick, query: ui.NewSignal(""), at: ui.NewSignal[int64](0),
		list: ui.NewScrollState(), one: ui.NewScrollState(), pen: newPen(lib, pick), beat: kit.NewBeat()}
}

// all、uses 同 Library 里的，绑定里读会跟着变。
func (b *Cupboard) all() []Skill        { b.beat.Heed(); return b.lib.Skills() }
func (b *Cupboard) uses(id int64) []Use { b.beat.Heed(); return b.lib.Uses(id) }

// Show 打开一个技能，0 是回到列表。
func (b *Cupboard) Show(id int64) {
	if was := b.at.Peek(); id == 0 && was != 0 {
		b.last = was
	}
	b.at.Set(id)
}

// Page 是设置窗口里的那一页。
func (b *Cupboard) Page() *kit.Page {
	inside := func() bool { return b.at.Get() != 0 }
	return &kit.Page{
		Title: func() string {
			if k, ok := b.find(b.at.Get()); ok {
				return k.Title
			}
			return locales.SettingsSkills()
		},
		Follow: func() { b.beat.Follow(b.lib.Watch) },
		Deep:   inside, Back: func() { b.Show(0) },
		Trouble: func() string {
			if slices.ContainsFunc(b.all(), func(k Skill) bool { return b.missed(k.ID) > 0 }) {
				return kit.NotInForce()
			}
			return ""
		},
		Action: func() {
			ui.Show(inside, func() {
				kit.Button(locales.CommonEdit(), kit.Plain, func() { b.pen.edit(b.at.Peek()) })
			}, func() {
				ui.Show(func() bool { return len(b.all()) > 0 }, func() { kit.Button(locales.SkillsNew(), kit.Plain, b.pen.fresh) })
			})
		},
		Body: func() {
			// 看着的那个没了，就回到列表。
			ui.Watch(func() bool { _, ok := b.find(b.at.Get()); return ok || !inside() }, func(ok, _ bool) {
				if !ok {
					b.Show(0)
				}
			})
			ui.DynamicOn(b.at.Get, func(id int64) {
				if id == 0 {
					b.shelf()
				} else {
					b.open(id)
				}
			})
			b.pen.dialog(b.Show)
		},
	}
}

func (b *Cupboard) find(id int64) (Skill, bool) {
	all := b.all()
	if i := slices.IndexFunc(all, func(k Skill) bool { return k.ID == id }); i >= 0 {
		return all[i], true
	}
	return Skill{}, false
}

// missed 是开着它却没拿到的有几头。
func (b *Cupboard) missed(id int64) (n int) {
	for _, u := range b.uses(id) {
		if u.State == Failed {
			n++
		}
	}
	return n
}

// whose 说一个技能开给了谁。
func whose(k Skill, uses []Use) kit.Mark {
	on, missed := 0, 0
	for _, u := range uses {
		if u.State != Off {
			on++
		}
		if u.State == Failed {
			missed++
		}
	}
	switch {
	case missed > 0:
		return kit.Mark{Text: locales.SkillsMissed(missed)}
	case k.Everyone && on == len(uses):
		return kit.Mark{Text: locales.SkillsForAll()}
	case on == 0:
		return kit.Mark{Text: locales.SkillsForNone()}
	}
	return kit.Mark{Text: locales.SkillsForSome(on)}
}

// shelf 是一列技能，上面一个搜索框。
func (b *Cupboard) shelf() {
	type seen struct {
		all, hits []Skill
	}
	have := ui.NewMemoFunc(func() seen { return seen{b.all(), b.lib.Search(b.query.Get())} }, nil)
	kit.Leaf(b.list, locales.SettingsSkills(), func() {
		ui.Show(func() bool { return len(have.Get().all) > 0 }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(theme.MD)).Children(func() {
				f := kit.SearchField(b.query, locales.SkillsSearch())
				f.Style(s.Width(s.Fill))
				ui.Shortcut(ui.Cmd, ui.KeyF, func() { f.Focus() })
				ui.Show(func() bool { return len(have.Get().hits) > 0 }, func() {
					kit.Group("", locales.SkillsDetail(), func() {
						kit.Rows(func() []int64 {
							var out []int64
							for _, k := range have.Get().hits {
								out = append(out, k.ID)
							}
							return out
						}, theme.MD, b.row)
					})
				}, func() {
					ui.Text(func() string { return locales.SkillsSearchNone(kit.Fold(b.query.Get(), 20)) }).
						Style(theme.Body, s.TextColor(theme.Secondary), s.Padding(theme.XL), s.TextAlign(s.Center), s.Width(s.Fill)).Role(ui.RoleStatus)
				})
			})
		}, func() {
			kit.Blank("book.closed", locales.SkillsNone(), locales.SkillsNoneDetail(), func() {
				kit.Button(locales.SkillsNew(), kit.Prominent, b.pen.fresh)
			})
		})
	})
}

func (b *Cupboard) row(id int64) {
	k := func() Skill { k, _ := b.find(id); return k }
	mark := func() kit.Mark { return whose(k(), b.uses(id)) }
	l := kit.Line("", theme.RowTall, func() { b.Show(id) }, func() {
		kit.Two(func() { ui.Text(func() string { return k().Title }).Style(theme.Body, theme.OneLine) }, func() {
			ui.Text(func() string { return k().When }).Style(theme.Note, theme.OneLine)
		})
		kit.Marked(mark)
		kit.Icon("chevron.right", theme.IconTick, theme.Tertiary)
	}).Label(func() string { return kit.Say(k().Title, k().When, mark().Text) })
	if b.last == id {
		b.last = 0
		l.AutoFocus()
	}
	l.ContextMenu(func(m *ui.Menu) {
		m.Item(locales.CommonEdit()).Icon(kit.MenuIcon("pencil")).OnClick(func() { b.pen.edit(id) })
		m.Item(locales.SkillsDelete()).Icon(kit.MenuIcon("trash")).Danger().OnClick(func() { b.drop(id) })
	})
}

// mark 是一个技能在一头鲸鱼那里的说法。
func (b *Cupboard) mark(u Use) kit.Mark {
	switch u.State {
	case Waiting:
		return kit.Mark{Text: kit.NextTalk()}
	case Failed:
		return kit.Mark{Text: kit.NotInForce(), Why: u.Why, Raw: u.Detail, Fix: locales.CommonTryAgain(), Do: func() {
			kit.Tell(locales.CommonFailed(), b.lib.SetForWhale(u.Skill, u.Whale, true))
		}}
	}
	return kit.Mark{}
}

// open 是一个技能：什么时候用、开给谁、怎么做、随带的文件。
func (b *Cupboard) open(id int64) {
	k := func() Skill { k, _ := b.find(id); return k }
	use := func(whale int64) Use {
		all := b.uses(id)
		if i := slices.IndexFunc(all, func(u Use) bool { return u.Whale == whale }); i >= 0 {
			return all[i]
		}
		return Use{Skill: id, Whale: whale, State: Off}
	}
	b.one.ScrollTo(0, 0)
	kit.Leaf(b.one, locales.SettingsSkills(), func() {
		kit.Group(locales.SkillsWhen(), locales.SkillsWhenDetail(), func() {
			kit.Still(theme.Row, func() {
				ui.Text(func() string { return k().When }).Style(theme.Body, theme.Passage, s.MinWidth(0)).Selectable()
			})
		})
		kit.Group(locales.SkillsWho(), "", func() {
			whales.Sharing{
				All: b.pod, Everyone: func() bool { return k().Everyone }, SetEveryone: func(on bool) error { return b.lib.SetForEveryone(id, on) },
				On:  func(whale int64) bool { return use(whale).State != Off },
				Set: func(whale int64, on bool) error { return b.lib.SetForWhale(id, whale, on) }, Mark: func(whale int64) kit.Mark { return b.mark(use(whale)) },
			}.View()
		})
		// 全文另外读，改过了再读一遍。
		ui.DynamicOn(func() time.Time { return k().Changed }, func(at time.Time) {
			t, err := b.lib.Text(id)
			if err != nil {
				kit.Group(locales.SkillsHow(), "", func() { kit.Fact("exclamationmark.circle", locales.SkillsUnreadable(), err.Error(), nil) })
				return
			}
			kit.Group(locales.SkillsHow(), locales.SkillsHowDetail(kit.Day(at, b.now()), t.Name), func() {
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
	kit.Entry(theme.Row, func() { kit.Icon("doc", theme.IconBar, theme.Label) }, func() {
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
	b.last = 0
	b.at.Set(0)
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
	})
}

func blank(text string) bool { return strings.TrimSpace(text) == "" }
