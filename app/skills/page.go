package skills

import (
	"hash/fnv"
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

// At 是打开技能窗口时停在哪：一个技能，或者一份草稿。都没说就停在上次那个。
type At struct {
	ID    int64
	Draft int64
}

// 左边那一列里的几种行。装着的从 installedFirst 往上编，以前存下的是库里的号，小的正数。
// 别的都是负的，有了才出现：几个分组的标题，草稿，别处来的，和文件夹读不出来时的那一行。
const (
	installedFirst int64 = 1 << 62
	draftsHead     int64 = -1 << 40
	foreignHead    int64 = draftsHead - 1
	keptHead       int64 = draftsHead - 2
	unreadRow      int64 = draftsHead - 3
	foreignFirst   int64 = -1 << 41 // 别处来的第 i 个是 foreignFirst - i
)

// InstalledID 是装着的一个技能的号，照它的文件夹名算，应用关了再开还是它。
func InstalledID(folder string) int64 {
	h := fnv.New64a()
	h.Write([]byte(folder))
	return installedFirst + int64(h.Sum64()&(1<<48-1))
}

func isHead(id int64) bool { return id == draftsHead || id == foreignHead || id == keptHead }

// draftKey 是一份草稿在左边那一列里的编号。
func draftKey(id int64) int64 { return -id }

// Cupboard 是技能窗口里的东西，只看不改：左边是这台电脑上装着的，右边是选中的那一个。
// 以前在应用里存下的、还没写好的草稿和别处来的，有了才跟在后面。
type Cupboard struct {
	Doors
	lib   Library
	query *ui.Signal[string]
	at    *ui.Signal[int64]
	beat  kit.Beat
}

// Doors 是技能窗口要问外面的和能去的地方。
type Doors struct {
	Pod    func() []whales.Whale   // 左栏里的那些，归档了的也在
	Card   func(Draft)             // 去对话里看一份写好的草稿的卡片
	Talk   func(Place)             // 去对话里的一处
	Reveal func(path string) error // 在访达里显示
}

// NewCupboard 做一个。
func NewCupboard(lib Library, doors Doors) *Cupboard {
	return &Cupboard{Doors: doors, lib: lib, query: ui.NewSignal(""), at: ui.NewSignal[int64](0), beat: kit.NewBeat()}
}

// pod 是还在左栏里的，谁能用说的是它们。
func (b *Cupboard) pod() []whales.Whale { return whales.Here(b.Pod()) }

// 下面几样同 Library 里的，绑定里读会跟着变。
func (b *Cupboard) installed() []Installed { b.beat.Heed(); return b.lib.Installed() }
func (b *Cupboard) root() Root             { b.beat.Heed(); return b.lib.Root() }
func (b *Cupboard) all() []Skill           { b.beat.Heed(); return b.lib.Skills() }
func (b *Cupboard) uses(id int64) []Use    { b.beat.Heed(); return b.lib.Uses(id) }
func (b *Cupboard) drafts() []Draft        { b.beat.Heed(); return b.lib.Drafts() }

// Show 停在一个技能或一份草稿上。正搜着别的就先清掉，左边才看得见它。
func (b *Cupboard) Show(at At) {
	id := at.ID
	if id == 0 && at.Draft != 0 {
		id = draftKey(at.Draft)
	}
	if id != 0 {
		b.query.Set("")
		b.at.Set(id)
	}
}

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

// rows 是左边从上到下：装着的，以前存下的，草稿，别处来的。搜的时候只有搜到的技能。
func (b *Cupboard) rows(heads bool) []int64 {
	var out []int64
	add := func(head int64, ids []int64) {
		if heads && head != 0 && len(ids) > 0 {
			out = append(out, head)
		}
		out = append(out, ids...)
	}
	if query := b.query.Get(); heads && query != "" {
		b.beat.Heed()
		here, kept := Search(b.lib, query)
		add(0, ids(here, installedID))
		add(keptHead, ids(kept, keptID))
		return out
	}
	if b.root().Unread != "" {
		add(0, []int64{unreadRow})
	}
	add(0, ids(b.installed(), installedID))
	add(keptHead, ids(b.all(), keptID))
	add(draftsHead, ids(b.drafts(), func(d Draft) int64 { return draftKey(d.ID) }))
	var foreign []int64
	for i := range b.strangers() {
		foreign = append(foreign, foreignFirst-int64(i))
	}
	add(foreignHead, foreign)
	return out
}

func installedID(k Installed) int64 { return k.ID }
func keptID(k Skill) int64          { return k.ID }

func ids[T any](all []T, id func(T) int64) []int64 {
	out := make([]int64, len(all))
	for i, k := range all {
		out[i] = id(k)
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
		Head: isHead,
		Look: b.look,
		Menu: func(id int64, m *ui.Menu) {
			if path := b.path(id); path != "" {
				m.Item(locales.FilesReveal()).Icon(kit.MenuIcon(kit.SymFolder)).OnClick(func() { b.reveal(path) })
			}
			if d, ok := b.draft(id); ok {
				for _, a := range b.doings(d) {
					m.Item(a.label).OnClick(a.do)
				}
			}
		},
		Query: b.query, Find: locales.SkillsSearch, Lost: func() string { return locales.SkillsSearchNone(kit.Fold(b.query.Get(), 20)) },
		Action: func(id int64) {
			if path := ui.Untrack(func() string { return b.path(id) }); path != "" {
				kit.Button(locales.FilesReveal(), kit.Plain, func() { b.reveal(path) })
			}
		},
		Page: func(id int64) {
			kit.Leaf(ui.NewScrollState(), locales.SettingsSkills(), func() {
				switch {
				case id >= installedFirst:
					b.open(id)
				case id > 0:
					b.kept(id)
				case id == unreadRow:
					b.unread()
				case id > foreignFirst:
					b.drafted(id)
				default:
					b.foreign(int(foreignFirst - id))
				}
			})
		},
		Blank: func() {
			kit.Blank(kit.Skill, locales.SkillsEmpty(), locales.SkillsEmptyDetail(b.lib.Root().Place), nil)
		},
	}.View()
}

// path 是右边这一个在盘上的哪里，装着的才有。
func (b *Cupboard) path(id int64) string {
	switch {
	case id == unreadRow:
		return b.root().Path
	case id >= installedFirst:
		return b.here(id).Path
	}
	return ""
}

func (b *Cupboard) reveal(path string) { kit.Tell(locales.CommonNotOpened(), b.Reveal(path)) }

// look 是左边一行的样子，出了事才在行尾写两三个字。
func (b *Cupboard) look(id int64) kit.ShelfLook {
	bad := func(l kit.ShelfLook, is bool) kit.ShelfLook {
		if is {
			l.State = kit.NotInForce()
		}
		return l
	}
	switch {
	case id == keptHead:
		return kit.ShelfLook{Title: locales.SkillsKept()}
	case id == draftsHead:
		return kit.ShelfLook{Title: locales.HandDrafts()}
	case id == foreignHead:
		return kit.ShelfLook{Title: locales.HandForeign()}
	case id == unreadRow:
		return kit.ShelfLook{Title: b.root().Place, Under: locales.SkillsRootUnread()}
	case id >= installedFirst:
		k := b.here(id)
		return bad(kit.ShelfLook{Title: k.Name, Under: k.When}, b.failed(k))
	case id > 0:
		k, _ := b.find(id)
		return bad(kit.ShelfLook{Title: k.Title, Under: k.When}, len(b.missed(id)) > 0)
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

// here 是装着的一个，刚被拿走的就是零值。
func (b *Cupboard) here(id int64) Installed {
	all := b.installed()
	if i := slices.IndexFunc(all, func(k Installed) bool { return k.ID == id }); i >= 0 {
		return all[i]
	}
	return Installed{}
}

// failed 报告装着的一个是不是没生效。只有归档了的那几头没拿到的不算，它们这会儿用不着。
func (b *Cupboard) failed(k Installed) bool {
	return k.Why != "" && (len(k.Missed) == 0 || len(b.names(k.Missed)) > 0)
}

// names 是 of 里还在左栏的那几头叫什么。
func (b *Cupboard) names(of []int64) []string {
	return whales.Names(b.pod(), func(w int64) bool { return slices.Contains(of, w) })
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

// open 是装着的一个，一篇从上读到下的东西：标题在工具栏里，底下是它说的什么时候用，再是正文。
// 出了事夹在中间说。随带的文件和它在哪跟在后面。
func (b *Cupboard) open(id int64) {
	k := func() Installed { return b.here(id) }
	when(func() string { return k().When })
	b.ails(id)
	ui.DynamicOn(func() string { return k().Body }, text)
	ui.DynamicOnFunc(func() []Carried { return k().Files }, files, slices.Equal)
	kit.Group("", "", func() {
		ui.DynamicOn(func() string { return k().Place }, func(place string) { kit.Fact(kit.SymFolder, place, "", nil) })
	})
}

// ails 是装着的一个有什么要说的：没到鲸鱼手上，点名才用，有东西没带上。都没有就什么都不画。
func (b *Cupboard) ails(id int64) {
	k := func() Installed { return b.here(id) }
	// 说的是哪几头。所有的都是就空着，不一头头数。
	some := func(ids []int64) string {
		if named := b.names(ids); len(named) < len(b.pod()) {
			return kit.List(named...)
		}
		return ""
	}
	bad := func() string {
		switch who := some(k().Missed); {
		case !b.failed(k()):
			return ""
		case who != "":
			return kit.Named(locales.SkillsNotFor, who)
		}
		return kit.NotInForce()
	}
	waits := func() string {
		switch who := some(k().Waiting); {
		case k().Why != "" || len(b.names(k().Waiting)) == 0:
			return ""
		case who != "":
			return kit.Named(locales.AccessNextTalk, who)
		}
		return kit.NextTalk()
	}
	named := func() string {
		if !k().ByName {
			return ""
		}
		return locales.SkillsByName(k().Name)
	}
	left := func() string {
		if n := len(k().Left); n > 0 {
			return locales.SkillsLeft(n)
		}
		return ""
	}
	line := func(words func() string, more func() kit.Mark) {
		ui.Show(func() bool { return words() != "" }, func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				kit.Still(theme.Row, func() { ui.Text(words).Style(theme.Body, s.MinWidth(0)) })
				kit.Explained(theme.MD, more)
			})
		})
	}
	nothing := func() kit.Mark { return kit.Mark{} }
	ui.Show(func() bool { return bad()+waits()+named()+left() != "" }, func() {
		kit.Group("", "", func() {
			line(bad, func() kit.Mark {
				m := kit.Mark{Why: k().Why, Raw: k().Detail}
				if k().Fixable {
					m.Fix, m.Do = locales.CommonTryAgain(), b.again
				}
				return m
			})
			line(waits, nothing)
			line(named, nothing)
			line(left, func() kit.Mark { return kit.Mark{Why: kit.List(k().Left...)} })
		})
	})
}

func (b *Cupboard) again() { kit.Tell(locales.CommonFailed(), b.lib.Again()) }

// unread 是装技能的文件夹这会儿读不出来。
func (b *Cupboard) unread() {
	kit.Group("", "", func() {
		kit.Still(theme.Row, func() { ui.Text(locales.SkillsRootUnread()).Style(theme.Body, s.MinWidth(0)) })
		kit.Explained(theme.MD, func() kit.Mark {
			return kit.Mark{Why: locales.SkillsRootKept(), Raw: b.root().Unread, Fix: locales.CommonTryAgain(), Do: b.again}
		})
	})
}

// kept 是以前在应用里存下的一个，和装着的一样排，另外说得出从哪段对话来。
func (b *Cupboard) kept(id int64) {
	k := func() Skill { k, _ := b.find(id); return k }
	when(func() string { return k().When })
	b.trouble(id)
	// 全文另外读，变过了再读一遍。
	ui.DynamicOn(func() time.Time { return k().Changed }, func(time.Time) {
		t, err := b.lib.Text(id)
		if err != nil {
			kit.Group("", "", func() { kit.Fact(kit.SymTrouble, locales.SkillsUnreadable(), err.Error(), nil) })
			return
		}
		text(t.Body)
		var all []Carried
		for _, f := range t.Files {
			all = append(all, Carried{Path: f.Path, Size: int64(len(f.Content))})
		}
		files(all)
	})
	from := func() string { return whales.Named(k().From.Whale, b.Pod()) } // 那头不在了就没有名字，也就不说
	ui.Show(func() bool { return from() != "" }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, theme.MD)).Children(func() {
			kit.Trail(func() string { return kit.Named(locales.SkillsFrom, from()) }, func() { b.Talk(ui.Untrack(k).From) })
		})
	})
}

// when 是标题底下那几行灰字，什么时候用它。没有就不占地方。
func when(words func() string) {
	ui.Show(func() bool { return words() != "" }, func() {
		passage(func() { ui.Text(words).Style(used, s.MinWidth(0)).Selectable() })
	})
}

// text 是正文，照对话里的排法直接写在纸面上。
func text(body string) {
	if body != "" {
		passage(func() { markdown.View(body, &markdown.Options{Theme: theme.Markdown()}).Style(s.Width(s.Fill)) })
	}
}

// manyFiles 起，随带的文件先收着。
const manyFiles = 8

// files 是随带的文件。
func files(all []Carried) {
	rows := func() {
		for _, f := range all {
			attached(f)
		}
	}
	switch n := len(all); {
	case n == 0:
	case n < manyFiles:
		kit.Group(locales.SkillsFiles(), "", rows)
	default:
		kit.Unfold(ui.NewSignal(false), locales.SkillsFilesMany(n), func() { kit.Group("", "", rows) })
	}
}

// used 是标题底下那一行，什么时候用。
var used = s.Of(theme.Body, theme.Passage, s.TextColor(theme.Secondary))

// passage 是直接写在纸面上的一段，左边和工具栏里的标题对齐。
func passage(fn func()) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(0, theme.MD), s.Shrink(0)).Children(fn)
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
						return kit.Mark{Why: u.Why, Raw: u.Detail, Fix: locales.CommonTryAgain(), Do: b.again}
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
		return []doing{{locales.FilesGoChat(), func() { b.Card(d) }, true}}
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
}

// foreign 是别处来的一个：只说它在哪，应用不改也不删。
func (b *Cupboard) foreign(i int) {
	x := func() stranger {
		if all := b.strangers(); i < len(all) {
			return all[i]
		}
		return stranger{}
	}
	kit.Group("", "", func() {
		ui.DynamicOn(func() string { return kit.List(x().whales...) }, func(names string) {
			kit.Fact(kit.SymFolder, kit.Named(locales.SkillsForeignIn, names), locales.SkillsForeignDetail(), nil)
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

// attached 是随带的一个文件。
func attached(f Carried) {
	kit.Entry(theme.Row, func() { kit.Icon(kit.FileIcon(f.Path), theme.IconRow, theme.Secondary) }, func() {
		ui.Text(f.Path).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0)).TruncateMiddle()
		if f.Script {
			ui.Text(locales.SkillsScript()).Style(theme.Note, s.Shrink(0))
		}
		ui.Text(kit.Bytes(f.Size)).Style(theme.Note, theme.Figures, s.Shrink(0))
	})
}
