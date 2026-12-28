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

// At 是打开技能窗口时去哪。ID 是零就停在原处，不然直接推进来那一个的一页。
type At struct{ ID int64 }

// installedFirst 起是装着的技能的号。
const installedFirst int64 = 1 << 62

// InstalledID 是装着的一个技能的号，照它的文件夹名算，应用关了再开还是它。
func InstalledID(folder string) int64 {
	h := fnv.New64a()
	h.Write([]byte(folder))
	return installedFirst + int64(h.Sum64()&(1<<48-1))
}

// toSearch 是回到那一列以后键盘落在搜索框里。
const toSearch int64 = -1

// Cupboard 是技能窗口里的东西，只看不改。照系统设置的一页：居中一列，没生效的一组在前，
// 再是好好的，底下一行说它们在哪。点一行推进来它那一页，返回又是这一列，还在原来滚到的地方。
type Cupboard struct {
	Doors
	lib   Library
	query *ui.Signal[string]
	want  *ui.Signal[int64] // 该推进来哪一个，0 是没有
	drawn *ui.Signal[int64] // 正画着哪一个，退回去的路上还画着它
	land  *ui.Signal[int64] // 回到那一列以后键盘落在哪：一行的号，或者 toSearch，0 是不用管
	beat  kit.Beat
	rows  map[int64]ui.Element // 这会儿画着的每一行，键盘在行间走
	field ui.Element
}

// Doors 是技能窗口要问外面的和能去的地方。
type Doors struct {
	Pod    func() []whales.Whale   // 左栏里的那些，归档了的也在
	Reveal func(path string) error // 在访达里显示
}

// NewCupboard 做一个。
func NewCupboard(lib Library, doors Doors) *Cupboard {
	return &Cupboard{Doors: doors, lib: lib, query: ui.NewSignal(""), want: ui.NewSignal[int64](0), drawn: ui.NewSignal[int64](0), land: ui.NewSignal[int64](0),
		beat: kit.NewBeat(), rows: map[int64]ui.Element{}}
}

// pod 是还在左栏里的，谁能用说的是它们。
func (b *Cupboard) pod() []whales.Whale { return whales.Here(b.Pod()) }

// 下面几样同 Library 里的，绑定里读会跟着变。
func (b *Cupboard) installed() []Installed { b.beat.Heed(); return b.lib.Installed() }
func (b *Cupboard) root() Root             { b.beat.Heed(); return b.lib.Root() }

// Show 推进来一个技能的一页，窗口开没开都能叫。正搜着别的就先清掉，返回时那一列里有它。
func (b *Cupboard) Show(at At) {
	if at.ID != 0 {
		b.query.Set("")
		b.want.Set(at.ID)
	}
}

// leave 退回那一列，键盘回到刚才那一行上。
func (b *Cupboard) leave() {
	if id := b.want.Peek(); id != 0 {
		b.land.Set(id)
		b.want.Set(0)
	}
}

// find 去搜索框，开着一页就先退回来。
func (b *Cupboard) find() {
	b.land.Set(toSearch)
	b.want.Set(0)
}

// View 画整个窗口的内容：底下一层是那一列，上面推进来的一页从右边滑进来。
func (b *Cupboard) View() {
	b.beat.Follow(b.lib.Watch)
	c := ui.Current()
	size := c.Size()
	in := ui.NewAnimated(0, theme.Slide)
	if id := b.want.Peek(); id != 0 { // 开窗口时就叫它去一页，不用滑
		b.drawn.Set(id)
		in.Jump(1)
	}
	ui.Watch(b.want.Get, func(now, _ int64) {
		if now != 0 {
			b.drawn.Set(now)
			in.Set(1)
			return
		}
		in.Set(0)
	})
	ui.Watch(func() bool { return b.want.Get() == 0 && in.Get() < 0.002 }, func(out, _ bool) {
		if out {
			b.drawn.Set(0)
		}
	})
	// 开着的那一个被别的工具拿走了，退回去。
	ui.Watch(func() bool { id := b.want.Get(); return id != 0 && b.here(id).ID == 0 }, func(lost, _ bool) {
		if lost {
			b.leave()
		}
	})
	opened := func() bool { return b.want.Get() != 0 }
	covered := func() bool { return b.drawn.Get() != 0 && in.Get() > 0.998 }
	// 那一列露出来了，键盘落回该去的地方。
	ui.Watch(func() int64 {
		if covered() || opened() {
			return 0
		}
		return b.land.Get()
	}, func(id, _ int64) {
		if id == 0 {
			return
		}
		b.land.Set(0)
		c.Post(func() { // 等它真的露出来，藏着的接不了键盘
			if id == toSearch {
				if b.field.Valid() {
					b.field.Focus()
				}
				return
			}
			if el, ok := b.rows[id]; ok && el.Valid() {
				el.Focus()
			}
		})
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative), s.Background(theme.Canvas)).Children(func() {
		ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0)).Hidden(covered).AccessHidden(opened).Children(b.list)
		ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Background(theme.Canvas),
			s.X(func() float32 { return (1 - in.Get()) * size.Get().Width })).
			Hidden(func() bool { return b.drawn.Get() == 0 }).AccessHidden(func() bool { return !opened() }).Children(func() {
			ui.DynamicOn(b.drawn.Get, func(id int64) {
				if id != 0 {
					b.page(id)
				}
			})
		})
	})
	ui.Show(opened, func() {
		ui.Shortcut(0, ui.KeyEscape, b.leave)
		ui.Shortcut(ui.Cmd, ui.KeyBracketLeft, b.leave)
	})
	ui.Shortcut(ui.Cmd, ui.KeyF, b.find)
}

// margins 是头上左右两边空出多宽：头上的东西跟着那一列走，不跟着窗口边。返回和标题从那一列的左边起，
// 右上角的按钮到那一列的右边止。窗口窄到那一列挤着红绿灯了，左边才让开红绿灯。
func margins() (lead, trail func() float32) {
	c := ui.Current()
	size, bar, widest := c.Size(), c.TitleBar(), theme.Pt(theme.SkillsColumn)
	trail = func() float32 { // 那一列居中，最宽 widest，两边至少留 LG，同 column
		w := size.Get().Width
		return (w - min(widest(), w-2*theme.LG)) / 2
	}
	return func() float32 { return max(theme.SM+bar.Get().Left, trail()) }, trail
}

// column 是居中的那一列，最宽 SkillsColumn，跟着字号走。头上的东西照它摆，见 margins。
func column(fn func()) {
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.SkillsColumn)), s.AlignSelf(s.Center), s.Gap(theme.LG), s.Shrink(0)).Children(fn)
}

// list 是那一列：搜索框，没生效的，好好的，它们在哪。读不出来的话在最上面。
func (b *Cupboard) list() {
	some := func() bool { return len(b.installed()) > 0 }
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.PaddingTop(theme.BarHeight)).Children(func() {
		ui.Show(some, func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, theme.LG, theme.SM, theme.LG), s.Shrink(0), s.Justify(s.Center)).Children(func() {
				f := kit.SearchField(b.query, locales.SkillsSearch()).AutoFocus() // 一进来光标就在这里，下键到第一行
				f.OnKey(func(k ui.KeyEvent) bool {
					if k.Key == ui.KeyDown && k.Mods == 0 {
						b.step(toSearch, 1)
						return true
					}
					return false
				})
				f.Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.SkillsColumn)))
				b.field = f
			})
		})
		// 一个都没装、文件夹也好好的，整页是正中那一句话，没有能滚的东西。
		ui.Show(func() bool { return !some() && b.root().Unread == "" }, b.blank, func() { b.scroller(some) })
	})
	lead, _ := margins()
	kit.PageHead(kit.PageTop{Lead: lead, Name: locales.SettingsSkills})
}

// found 是搜到的，没在搜就是装着的全部。
func (b *Cupboard) found() []Installed {
	if q := b.query.Get(); q != "" {
		b.beat.Heed()
		return Search(b.lib, q)
	}
	return b.installed()
}

// bad 是搜到的里没生效的，fine 是好好的。
func (b *Cupboard) bad() []Installed {
	return slices.DeleteFunc(slices.Clone(b.found()), func(k Installed) bool { return !b.failed(k) })
}
func (b *Cupboard) fine() []Installed { return slices.DeleteFunc(slices.Clone(b.found()), b.failed) }

// step 把键盘从 from 那一行挪到上一行（-1）或下一行（1），和画出来的顺序一样：没生效的在前。
// 第一行再往上是搜索框，最后一行再往下不动。
func (b *Cupboard) step(from int64, way int) {
	all := ui.Untrack(func() []int64 { return append(ids(b.bad()), ids(b.fine())...) })
	i := slices.Index(all, from) + way
	switch {
	case i < 0 && b.field.Valid():
		b.field.Focus()
	case i >= 0 && i < len(all):
		if el, ok := b.rows[all[i]]; ok && el.Valid() {
			el.Focus()
			el.ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
	}
}

// scroller 是那一列里能滚的部分。
func (b *Cupboard) scroller(some func() bool) {
	scroll := ui.NewScrollState()
	ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Position(s.Relative), s.Direction(s.Vertical)).Children(func() {
		ui.ScrollView().TrackScroll(scroll).Label(locales.SettingsSkills).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(theme.SM, theme.LG, theme.LG, theme.LG)).Children(func() {
			column(func() {
				ui.Show(func() bool { return b.root().Unread != "" }, b.unread)
				ui.Show(func() bool { return b.query.Get() != "" && len(b.found()) == 0 }, func() {
					kit.None(func() string { return locales.SkillsSearchNone(kit.Fold(b.query.Get(), 20)) })
				})
				// 再试一次是把没到鲸鱼手上的都再送一次，不分是哪一个，所以放在这一组的标题上。要去改文件才好的不算，
				// 文件夹读不出来时上面已经有一颗，做的是同一件事。
				retry := func() bool {
					return b.root().Unread == "" && slices.ContainsFunc(b.bad(), func(k Installed) bool { return k.Fixable })
				}
				ui.Show(func() bool { return len(b.bad()) > 0 }, func() {
					kit.GroupWith(locales.StateNotInForce(), "", func() {
						ui.Show(retry, func() { kit.Button(locales.CommonTryAgain(), kit.Quiet, b.again) })
					}, func() { b.rowsOf(b.bad) })
				})
				ui.Show(func() bool { return len(b.fine()) > 0 }, func() {
					kit.Group("", "", func() { b.rowsOf(b.fine) })
				})
				ui.Show(func() bool { return some() && b.query.Get() == "" }, b.footer) // 搜的时候只看搜到的
			})
		})
		kit.Edge(func() float32 { return 0 }, false).Style(ui.LiveOpacity(func() float32 { return min(max(scroll.Y()/theme.EdgeFade, 0), 1) }))
	})
}

func ids(all []Installed) []int64 {
	out := make([]int64, len(all))
	for i, k := range all {
		out[i] = k.ID
	}
	return out
}

// rowsOf 是一组里的行。
func (b *Cupboard) rowsOf(of func() []Installed) {
	ui.For(ui.NewMemoFunc(func() []int64 { return ids(of()) }, slices.Equal), func(id int64) int64 { return id }, b.row)
}

// row 是一行：名字，底下灰字是什么时候用，没生效的写为什么。点名才用的行尾一个记号，最后是箭头。
// 整行是一颗按钮，推进来它那一页，所以里面不再放按钮：读屏念不到按钮里的按钮。
func (b *Cupboard) row(id int64) {
	k := func() Installed { return b.here(id) }
	under := func() string {
		if b.failed(k()) {
			return k().Why
		}
		return k().When
	}
	said := func() string {
		named := ""
		if k().ByName {
			named = locales.SkillsByName(k().Name)
		}
		return kit.Say(k().Name, under(), named)
	}
	el := kit.Line("", theme.Row, func() { b.want.Set(id) }, func() {
		kit.Two(func() {
			ui.Text(func() string { return k().Name }).Style(theme.Body, theme.OneLine, s.TextColor(theme.Label))
		}, func() {
			ui.Show(func() bool { return under() != "" }, func() {
				ui.Text(under).Style(note, s.MaxLines(2))
			})
		})
		// 和底下那行说明同一种灰字。和箭头一起在整行的正中：两样都是行尾的附件，竖着对齐在一条线上才稳，
		// 名字底下那一行长短不一，跟着名字的基线走，两行的和一行的就不在一个高度上了。
		ui.Show(func() bool { return k().ByName }, func() {
			ui.Text(locales.SkillsByNameTag).Style(note, theme.OneLine, s.Shrink(0)).Tooltip(func() string { return locales.SkillsByName(k().Name) })
		})
		kit.Arrow()
	}).Label(said).Style(kit.TallWhen(func() bool { return under() != "" }))
	el.OnKey(func(e ui.KeyEvent) bool {
		switch {
		case e.Key == ui.KeyDown && e.Mods == 0:
			b.step(id, 1)
		case e.Key == ui.KeyUp && e.Mods == 0:
			b.step(id, -1)
		default:
			return false
		}
		return true
	})
	b.rows[id] = el
	ui.OnCleanup(func() {
		if b.rows[id] == el {
			delete(b.rows, id)
		}
	})
}

// footer 是那一列底下一行灰字，说它们装在哪，后面跟着在访达中显示。
func (b *Cupboard) footer() {
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, theme.MD), s.Gap(theme.SM), s.Wrap(true), s.Align(s.Baseline)).Children(func() {
		ui.Text(func() string { return locales.SkillsWhere(b.root().Place) }).Style(theme.Note, s.MinWidth(0))
		kit.Button(locales.FilesReveal(), kit.Quiet, func() { b.reveal(b.root().Path) })
	})
}

// blank 是一个都没装：正中一句话说放到哪，文件夹已经在了就能去看。
func (b *Cupboard) blank() {
	ui.DynamicOn(b.root, func(r Root) {
		var more func()
		if !r.Absent {
			more = func() { kit.Button(locales.FilesReveal(), kit.Plain, func() { b.reveal(r.Path) }) }
		}
		kit.Blank(kit.Skill, "", locales.SkillsEmptyDetail(r.Place), more)
	})
}

func (b *Cupboard) reveal(path string) { kit.Tell(locales.CommonNotOpened(), b.Reveal(path)) }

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

// page 是推进来的一页：头上左边返回，名字是标题，右边在访达中显示。
func (b *Cupboard) page(id int64) {
	k := func() Installed { return b.here(id) }
	name := func() string { return k().Name }
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Role(ui.RoleGroup).Label(name).Children(func() {
		kit.Leaf(ui.NewScrollState(), ui.Untrack(name), func() {
			column(func() { b.open(id) })
		})
		lead, trail := margins()
		kit.PageHead(kit.PageTop{Lead: lead, Trail: trail, Name: name, Back: b.leave, Tools: func() {
			kit.Button(locales.FilesReveal(), kit.Plain, func() { b.reveal(ui.Untrack(k).Path) })
		}})
	})
}

// open 是装着的一个，一篇从上读到下的东西：标题在头上，底下是它说的什么时候用，再是正文。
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
	failed := func() bool { return b.failed(k()) }
	ui.Show(func() bool { return failed() || waits()+named()+left() != "" }, func() {
		kit.Group("", "", func() {
			ui.Show(failed, func() {
				who := func() string {
					if who := some(k().Missed); who != "" {
						return kit.Named(locales.SkillsNotFor, who)
					}
					return ""
				}
				b.fault(k, who)
			})
			line(waits, nothing)
			line(named, nothing)
			line(left, func() kit.Mark { return kit.Mark{Why: kit.List(k().Left...)} })
		})
	})
}

// fault 是没生效的那一行，照系统设置里出了错的一项：为什么写在前面，只对几头没生效的，底下一行灰字是哪几头。
// 看原话、再试一次在同一行的右端，和整行的正中对齐。原话点开在这一行底下。
func (b *Cupboard) fault(k func() Installed, who func() string) {
	open := ui.NewSignal(false)
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		kit.Still(theme.Row, func() {
			// 同 kit.Two。上下多留一点，长的原因折成两行也不贴着边。
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.Hair), s.Padding(theme.XS, 0)).Children(func() {
				ui.Text(func() string { return k().Why }).Style(theme.Body, theme.Passage, s.MinWidth(0))
				ui.Show(func() bool { return who() != "" }, func() { ui.Text(who).Style(note, s.MinWidth(0)) })
			})
			ui.Show(func() bool { return k().Detail != "" }, func() {
				verb := func() string {
					if open.Get() {
						return locales.CommonHideOriginal()
					}
					return locales.CommonSeeOriginal()
				}
				kit.Turning(verb, func() { open.Set(!open.Peek()) }).Expanded(open)
			})
			ui.Show(func() bool { return k().Fixable }, func() { kit.Button(locales.CommonTryAgain(), kit.Plain, b.again) })
		}).Style(kit.TallWhen(func() bool { return who() != "" }))
		kit.Reveal(open.Get, func() {
			ui.Text(func() string { return k().Detail }).Style(theme.Code, s.TextColor(theme.Secondary), s.Padding(0, theme.MD, theme.MD, theme.MD)).Selectable()
		})
	})
}

func (b *Cupboard) again() { kit.Tell(locales.CommonFailed(), b.lib.Again()) }

// unread 是装技能的文件夹这会儿读不出来，在那一列的最上面。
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

// note 是一行里名字底下的灰字，行尾的点名才用也是它。
var note = s.Of(theme.Note, s.LineHeight(theme.LeadPassage))

// used 是标题底下那一行，什么时候用。
var used = s.Of(theme.Body, theme.Passage, s.TextColor(theme.Secondary))

// passage 是直接写在纸面上的一段，左边和组里的字对齐。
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
