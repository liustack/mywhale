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

// At 是打开技能窗口时停在哪：一个技能，一份草稿，或者弹出表单新写一个。都没说就停在上次那个。
type At struct {
	ID    int64
	Draft int64
	New   bool
}

// 左边那一列里不是技能的几行：草稿和别处来的，有了才出现，各在自己的分组底下。
// 技能的编号都是正的，这几样用负的，不会撞上。
const (
	draftsHead   int64 = -1 << 40
	foreignHead  int64 = draftsHead - 1
	foreignFirst int64 = -1 << 41 // 别处来的第 i 个是 foreignFirst - i
)

// draftKey 是一份草稿在左边那一列里的编号。
func draftKey(id int64) int64 { return -id }

// Cupboard 是技能窗口里的东西：左边一列技能，还没写好的草稿和别处来的跟在后面，右边是选中的那一个。
// 它比窗口长命，写到一半关了窗口，再打开能接着写。
type Cupboard struct {
	lib   Library
	pod   func() []whales.Whale
	now   func() time.Time
	card  func(Draft) // 去对话里看一份写好的草稿的卡片
	query *ui.Signal[string]
	at    *ui.Signal[int64]
	pen   *pen
	beat  kit.Beat
}

// NewCupboard 做一个。pick 打开系统的选文件窗口，不是在真窗口里就是 nil。card 去对话里那张草稿卡片。
func NewCupboard(lib Library, pod func() []whales.Whale, now func() time.Time, pick func() []string, card func(Draft)) *Cupboard {
	return &Cupboard{lib: lib, pod: pod, now: now, card: card, query: ui.NewSignal(""), at: ui.NewSignal[int64](0), pen: newPen(lib, pick), beat: kit.NewBeat()}
}

// all、uses、drafts 同 Library 里的，绑定里读会跟着变。
func (b *Cupboard) all() []Skill        { b.beat.Heed(); return b.lib.Skills() }
func (b *Cupboard) uses(id int64) []Use { b.beat.Heed(); return b.lib.Uses(id) }
func (b *Cupboard) drafts() []Draft     { b.beat.Heed(); return b.lib.Drafts() }

// Show 停在一个技能或一份草稿上，或者弹出表单。正搜着别的就先清掉，左边才看得见它。
func (b *Cupboard) Show(at At) {
	switch {
	case at.ID != 0:
		b.query.Set("")
		b.at.Set(at.ID)
	case at.Draft != 0:
		b.query.Set("")
		b.at.Set(draftKey(at.Draft))
	}
	if at.New {
		b.pen.fresh()
	}
}

// Closed 在窗口关了以后叫：盖在它上面的表单跟着关，下次打开只有窗口。换语言时画面也会重画，那时表单还开着。
func (b *Cupboard) Closed() { b.pen.open.Set(false) }

// stranger 是别人放进鲸鱼技能文件夹里的一个，应用不认识也不动，鲸鱼读得到。
type stranger struct {
	name   string
	whales []string // 在哪几头的文件夹里
}

// strangers 照名字排，同名的算一个。
func (b *Cupboard) strangers() []stranger {
	b.beat.Heed()
	var out []stranger
	for _, w := range b.pod() {
		for _, name := range b.lib.OfWhale(w.ID).Strangers {
			i := slices.IndexFunc(out, func(x stranger) bool { return x.name == name })
			if i < 0 {
				out, i = append(out, stranger{name: name}), len(out)
			}
			out[i].whales = append(out[i].whales, w.Name)
		}
	}
	slices.SortFunc(out, func(a, b stranger) int { return strings.Compare(a.name, b.name) })
	return out
}

// rows 是左边从上到下：技能，有草稿就接着草稿，有别处来的再接着它们。搜的时候只有搜到的技能。
func (b *Cupboard) rows(heads bool) []int64 {
	query := b.query.Get()
	if heads && query != "" {
		b.beat.Heed()
		return ids(b.lib.Search(query))
	}
	out := ids(b.all())
	if ds := b.drafts(); len(ds) > 0 {
		if heads {
			out = append(out, draftsHead)
		}
		for _, d := range ds {
			out = append(out, draftKey(d.ID))
		}
	}
	if ss := b.strangers(); len(ss) > 0 {
		if heads {
			out = append(out, foreignHead)
		}
		for i := range ss {
			out = append(out, foreignFirst-int64(i))
		}
	}
	return out
}

func ids(all []Skill) []int64 {
	out := make([]int64, len(all))
	for i, k := range all {
		out[i] = k.ID
	}
	return out
}

// View 画整个窗口的内容。
func (b *Cupboard) View() {
	b.beat.Follow(b.lib.Watch)
	kit.Shelf{
		Label: locales.SettingsSkills, At: b.at, High: theme.RowTall,
		All:  func() []int64 { return b.rows(false) },
		Rows: func() []int64 { return b.rows(true) },
		Head: func(id int64) bool { return id == draftsHead || id == foreignHead },
		Look: b.look,
		Menu: func(id int64, m *ui.Menu) {
			switch {
			case id > 0:
				m.Item(locales.CommonEdit()).Icon(kit.MenuIcon(kit.SymEdit)).OnClick(func() { b.pen.edit(id) })
				m.Item(locales.SkillsDelete()).Icon(kit.MenuIcon(kit.SymDelete)).Danger().OnClick(func() { b.drop(id) })
			case id > foreignFirst:
				if d, ok := b.draft(id); ok {
					for _, a := range b.doings(d) {
						m.Item(a.label).OnClick(a.do)
					}
				}
			}
		},
		Query: b.query, Find: locales.SkillsSearch, Lost: func() string { return locales.SkillsSearchNone(kit.Fold(b.query.Get(), 20)) },
		New: locales.SkillsNew, Fresh: b.pen.fresh,
		Action: func(id int64) {
			if id > 0 {
				kit.Button(locales.CommonEdit(), kit.Plain, func() { b.pen.edit(id) })
			}
		},
		Page: func(id int64) {
			switch {
			case id > 0:
				b.open(id)
			case id > foreignFirst:
				b.drafted(id)
			default:
				b.foreign(int(foreignFirst - id))
			}
		},
		Blank: func() {
			kit.Blank(kit.Skill, locales.SkillsNone(), locales.SkillsNoneDetail(), func() {
				kit.Button(locales.SkillsNew(), kit.Prominent, b.pen.fresh)
			})
		},
	}.View()
	b.pen.dialog(func(id int64) { b.Show(At{ID: id}) })
}

// look 是左边一行的样子，出了事才在行尾写两三个字。
func (b *Cupboard) look(id int64) kit.ShelfLook {
	switch {
	case id == draftsHead:
		return kit.ShelfLook{Title: locales.HandDrafts()}
	case id == foreignHead:
		return kit.ShelfLook{Title: locales.HandForeign()}
	case id > 0:
		k, _ := b.find(id)
		l := kit.ShelfLook{Title: k.Title, Under: k.When}
		if len(b.missed(id)) > 0 {
			l.State = kit.NotInForce()
		}
		return l
	case id > foreignFirst:
		d, _ := b.draft(id)
		l := kit.ShelfLook{Title: DraftName(d), Under: whales.Named(d.Whale, b.pod())}
		l.State, l.Busy = PhaseWord(d.Phase), d.Phase == Writing
		return l
	}
	all := b.strangers()
	if i := int(foreignFirst - id); i < len(all) {
		return kit.ShelfLook{Title: all[i].name, Under: kit.List(all[i].whales...)}
	}
	return kit.ShelfLook{}
}

func (b *Cupboard) find(id int64) (Skill, bool) {
	all := b.all()
	if i := slices.IndexFunc(all, func(k Skill) bool { return k.ID == id }); i >= 0 {
		return all[i], true
	}
	return Skill{}, false
}

func (b *Cupboard) draft(key int64) (Draft, bool) {
	all := b.drafts()
	if i := slices.IndexFunc(all, func(d Draft) bool { return draftKey(d.ID) == key }); i >= 0 {
		return all[i], true
	}
	return Draft{}, false
}

// missed 是开着它却没拿到的那几头。归档了的不算，它们这会儿用不着。
func (b *Cupboard) missed(id int64) []int64 { return b.in(id, Failed) }

// in 是这会儿在 state 的那几头，归档了的不算。
func (b *Cupboard) in(id int64, state State) (out []int64) {
	pod := b.pod()
	for _, u := range b.uses(id) {
		if u.State == state && slices.ContainsFunc(pod, func(k whales.Whale) bool { return k.ID == u.Whale }) {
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

// access 是谁能用这个技能。
func (b *Cupboard) access(id int64) whales.Access {
	return whales.Access{
		All: b.pod, Everyone: func() bool { k, _ := b.find(id); return k.Everyone }, SetEveryone: func(on bool) error { return b.lib.SetForEveryone(id, on) },
		On: func(whale int64) bool { return b.use(id, whale).State != Off }, Set: func(whale int64, on bool) error { return b.lib.SetForWhale(id, whale, on) },
	}
}

// open 是一个技能：出了事先说，再是什么时候用、怎么做、随带的文件。谁能用收在「更多」里，
// 不是给了所有鲸鱼的时候一打开就摊开着。
func (b *Cupboard) open(id int64) {
	k := func() Skill { k, _ := b.find(id); return k }
	access := b.access(id)
	kit.Leaf(ui.NewScrollState(), locales.SettingsSkills(), func() {
		b.trouble(id)
		kit.Group(locales.SkillsWhen(), locales.SkillsWhenDetail(), func() {
			kit.Still(theme.Row, func() {
				ui.Text(func() string { return k().When }).Style(theme.Body, theme.Passage, s.MinWidth(0)).Selectable()
			})
		})
		// 全文另外读，改过了再读一遍。
		ui.DynamicOn(func() time.Time { return k().Changed }, func(time.Time) {
			t, err := b.lib.Text(id)
			if err != nil {
				kit.Group(locales.SkillsHow(), "", func() { kit.Fact(kit.SymTrouble, locales.SkillsUnreadable(), err.Error(), nil) })
				return
			}
			kit.Group(locales.SkillsHow(), "", func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(theme.MD)).Children(func() {
					markdown.View(t.Body, &markdown.Options{Theme: theme.Markdown()}).Style(s.Width(s.Fill))
				})
			})
			if len(t.Files) > 0 {
				kit.Group(locales.SkillsFiles(), "", func() {
					for _, f := range t.Files {
						attached(f, nil)
					}
				})
			}
		})
		kit.Unfold(ui.NewSignal(!ui.Untrack(access.Usual)), locales.CommonMore(), func() {
			kit.Group("", "", access.Row)
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			kit.Button(locales.SkillsDelete(), kit.Plain, func() { b.drop(id) })
		})
	})
}

// trouble 是这个技能在哪几头那里没到手，好好的就什么都没有。没拿到的能再试，要等下次说话的照实写。
func (b *Cupboard) trouble(id int64) {
	waiting := func() []string {
		return whales.Names(b.pod(), func(w int64) bool { return slices.Contains(b.in(id, Waiting), w) })
	}
	ui.Show(func() bool { return len(b.missed(id))+len(waiting()) > 0 }, func() {
		kit.Group("", "", func() {
			ui.For(func() []int64 { return b.missed(id) }, func(whale int64) int64 { return whale }, func(whale int64) {
				ui.Column().Style(s.Width(s.Fill)).Children(func() {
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
			ui.Show(func() bool { return len(waiting()) > 0 }, func() {
				kit.Still(theme.Row, func() {
					ui.Text(func() string { return kit.Named(locales.AccessNextTalk, kit.List(waiting()...)) }).Style(theme.Body, s.MinWidth(0))
				})
			})
		})
	})
}

// doing 是对一份草稿能做的一件事。
type doing struct {
	label string
	do    func()
	main  bool
}

// doings 是一份草稿这会儿能做的：写好了去看卡片，正在写的能不写了，没写成的能再写或者不要。
func (b *Cupboard) doings(d Draft) []doing {
	drop := func() { kit.Tell(locales.CommonFailed(), b.lib.Drop(d.ID)) }
	switch d.Phase {
	case Ready:
		return []doing{{locales.FilesGoChat(), func() { b.card(d) }, true}}
	case Writing:
		return []doing{{locales.HandDraftStop(), drop, false}}
	}
	var out []doing
	if d.From != 0 {
		out = append(out, doing{locales.HandDraftRewrite(), func() {
			err := b.lib.Ask(d.Whale, d.From, d.To, d.Hint, d.Improves)
			if err == nil {
				err = b.lib.Drop(d.ID)
			}
			kit.Tell(locales.CommonFailed(), err)
		}, false})
	}
	return append(out, doing{locales.HandDraftDrop(), drop, false})
}

// drafted 是一份还没写好的草稿：谁在写、写到哪了，能做什么。写好的在对话里那张卡片上收下。
func (b *Cupboard) drafted(key int64) {
	d := func() Draft { d, _ := b.draft(key); return d }
	kit.Leaf(ui.NewScrollState(), locales.SettingsSkills(), func() {
		kit.Group("", "", func() {
			mark := func() kit.Mark {
				d := d()
				who := whales.Named(d.Whale, b.pod())
				switch d.Phase {
				case Writing:
					return kit.Mark{Text: kit.Named(locales.SkillsDraftWriting, who), Busy: true}
				case Ready:
					return kit.Mark{Text: kit.Named(locales.SkillsDraftReady, who)}
				}
				return kit.Mark{Text: kit.Named(locales.SkillsDraftFailed, who), Why: d.Why}
			}
			ui.DynamicOn(func() bool { return mark().Busy }, func(busy bool) {
				words := func() {
					ui.Text(func() string { return mark().Text }).Style(theme.Body, s.Grow(1), s.MinWidth(0))
				}
				if busy {
					kit.Entry(theme.Row, func() { kit.Busy(theme.SpinSmall) }, words).Role(ui.RoleStatus)
					return
				}
				kit.Still(theme.Row, words)
			})
			kit.Explained(theme.MD, mark)
		})
		ui.DynamicOn(func() Phase { return d().Phase }, func(Phase) {
			ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Justify(s.End)).Children(func() {
				for _, a := range b.doings(ui.Untrack(d)) {
					look := kit.Plain
					if a.main {
						look = kit.Prominent
					}
					kit.Button(a.label, look, a.do)
				}
			})
		})
	})
}

// foreign 是别处来的一个：只说它在哪，应用不改也不删。
func (b *Cupboard) foreign(i int) {
	x := func() stranger {
		if all := b.strangers(); i < len(all) {
			return all[i]
		}
		return stranger{}
	}
	kit.Leaf(ui.NewScrollState(), locales.SettingsSkills(), func() {
		kit.Group("", "", func() {
			ui.DynamicOn(func() string { return kit.List(x().whales...) }, func(names string) {
				kit.Fact(kit.SymFolder, kit.Named(locales.SkillsForeignIn, names), locales.SkillsForeignDetail(), nil)
			})
		})
	})
}

// DraftName 是一份草稿叫什么：写好了有名字，没写好就用你当时说的那句。
func DraftName(d Draft) string {
	switch {
	case d.Text.Title != "":
		return d.Text.Title
	case d.Hint != "":
		return d.Hint
	}
	return locales.HandDraftNew()
}

// PhaseWord 是一份草稿写到哪了，两三个字。
func PhaseWord(p Phase) string {
	switch p {
	case Writing:
		return locales.HandDraftWriting()
	case Ready:
		return locales.HandDraftReady()
	}
	return locales.HandDraftFailed()
}

// attached 是随带的一个文件，drop 不是 nil 就能去掉。
func attached(f File, drop func()) {
	kit.Entry(theme.Row, func() { kit.Icon(kit.FileIcon(f.Path), theme.IconRow, theme.Secondary) }, func() {
		ui.Text(f.Path).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0)).TruncateMiddle()
		ui.Text(kit.Bytes(int64(len(f.Content)))).Style(theme.Note, theme.Figures, s.Shrink(0))
		if drop != nil {
			kit.TakeOut(f.Path, drop)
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
