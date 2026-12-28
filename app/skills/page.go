package skills

import (
	"hash/fnv"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// At 是打开技能窗口时停在哪一个。没说就停在上次那个。
type At struct{ ID int64 }

// 左边那一列里的行。装着的从 installedFirst 往上编，文件夹读不出来时的那一行是 unreadRow。
const (
	installedFirst int64 = 1 << 62
	unreadRow      int64 = -1
)

// InstalledID 是装着的一个技能的号，照它的文件夹名算，应用关了再开还是它。
func InstalledID(folder string) int64 {
	h := fnv.New64a()
	h.Write([]byte(folder))
	return installedFirst + int64(h.Sum64()&(1<<48-1))
}

// Cupboard 是技能窗口里的东西，只看不改：左边是这台电脑上装着的，右边是选中的那一个。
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

// Show 停在一个技能上。正搜着别的就先清掉，左边才看得见它。
func (b *Cupboard) Show(at At) {
	if at.ID != 0 {
		b.query.Set("")
		b.at.Set(at.ID)
	}
}

// rows 是左边从上到下：读不出来的那一行，装着的。搜的时候只有搜到的。
func (b *Cupboard) rows(search bool) []int64 {
	if query := b.query.Get(); search && query != "" {
		b.beat.Heed()
		return ids(Search(b.lib, query), installedID)
	}
	var out []int64
	if b.root().Unread != "" {
		out = append(out, unreadRow)
	}
	return append(out, ids(b.installed(), installedID)...)
}

func installedID(k Installed) int64 { return k.ID }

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
		Look: b.look,
		Menu: func(id int64, m *ui.Menu) {
			if path := b.path(id); path != "" {
				m.Item(locales.FilesReveal()).Icon(kit.MenuIcon(kit.SymFolder)).OnClick(func() { b.reveal(path) })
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
				if id == unreadRow {
					b.unread()
					return
				}
				b.open(id)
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
	if id == unreadRow {
		return kit.ShelfLook{Title: b.root().Place, Under: locales.SkillsRootUnread()}
	}
	k := b.here(id)
	return bad(kit.ShelfLook{Title: k.Name, Under: k.When}, b.failed(k))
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
