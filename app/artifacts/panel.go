package artifacts

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Panel 是右侧栏里最近的几个产物。单击打开，空格快速查看，能拖到访达和别的应用。点「全部」去 all。
func Panel(fs *ui.Signal[[]File], shelf Shelf, peek *Peek, now func() time.Time, icon func(name string) string, all func()) {
	kit.SectionWith(locales.FilesHeading(), fs.Get, func(f File) int64 { return f.ID }, locales.FilesAll, kit.SectionMore{All: all}, func(f File) {
		row := kit.Line(label(f), theme.Row, func() { Open(f, shelf) }, func() {
			name(f, icon)
			ui.Text(func() string {
				if f.Gone {
					return locales.CommonGone()
				}
				return kit.When(f.At, now())
			}).Style(theme.Note, theme.Figures, s.Shrink(0))
		})
		handle(row, f, shelf, peek, fs.Peek, true)
		peek.row(f.ID, row)
	})
}

func label(f File) string {
	if f.Gone {
		return locales.CommonAbsent(f.Name)
	}
	return locales.ChatOpenFile(f.Name)
}

// name 是图标和名字，不在了的变淡。
func name(f File, icon func(string) string) {
	ink, word := theme.Secondary, theme.Label
	if f.Gone {
		ink, word = theme.Tertiary, theme.Secondary
	}
	ui.Box().Style(s.Width(theme.IconTool.Size), s.Align(s.Center), s.Shrink(0)).Children(func() { kit.Icon(icon(f.Name), theme.IconBar, ink) })
	ui.Text(f.Name).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0), s.TextColor(word)).TruncateMiddle()
}

// slot 是产物那一页里的一行：一组的标题，或者一个文件。
type slot struct {
	head        string
	at          int64 // 第几组
	file        File
	first, last bool
}

func (x slot) key() int64 {
	if x.head != "" {
		return -1 - x.at
	}
	return x.file.ID
}

var groups = []struct {
	is   Group
	name func() string
}{{Today, locales.FilesToday}, {ThisWeek, locales.FilesWeek}, {Earlier, locales.FilesEarlier}}

// slots 把文件按什么时候交的分好组，空的组不出现。
func slots(fs []File) []slot {
	var out []slot
	for i, g := range groups {
		in := slices.DeleteFunc(slices.Clone(fs), func(f File) bool { return f.Group != g.is })
		if len(in) == 0 {
			continue
		}
		out = append(out, slot{head: g.name(), at: int64(i)})
		for j, f := range in {
			out = append(out, slot{file: f, first: j == 0, last: j == len(in)-1})
		}
	}
	return out
}

// Page 是一头鲸鱼的全部产物：按今天、这周、更早分组，上面能搜。top 是上面被盖住多高。
func Page(whale int64, shelf Shelf, peek *Peek, now func() time.Time, icon func(name string) string, top func() float32) {
	query := ui.NewSignal("")
	fs := kit.Follow(shelf.Watch, func() []File { return shelf.Files(whale) })
	found := ui.NewMemoFunc(func() []File {
		all := fs.Get() // 有变化就重找
		if q := strings.TrimSpace(query.Get()); q != "" {
			return shelf.Search(whale, q)
		}
		return all
	}, nil)
	rows := ui.NewMemoFunc(func() []slot { return slots(found.Get()) }, nil)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.PaddingTop(top)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Padding(theme.SM, theme.PanelInset, theme.MD, theme.PanelInset), s.Shrink(0)).Children(func() {
			kit.SearchField(query, locales.FilesSearch()).AutoFocus().Style(s.Width(s.Fill))
		})
		ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
			list := ui.List(rows, slot.key, func(x slot, r ui.ListRow) {
				if x.head != "" {
					ui.Text(x.head).Style(theme.Section, s.Padding(theme.MD, theme.MD, theme.SM, theme.MD)).Role(ui.RoleHeading)
					return
				}
				entry(x, shelf, peek, now, icon, func() []File { return found.Peek() })
			}).EstimatedRowHeight(theme.RowTall).Label(locales.FilesHeading)
			list.AlwaysBounce()
			list.Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(0, theme.PanelInset, theme.LG, theme.PanelInset))
		}, func() {
			ui.Text(func() string {
				if strings.TrimSpace(query.Get()) != "" {
					return locales.CommonNotFound()
				}
				return locales.FilesNone()
			}).Style(theme.Body, s.TextColor(theme.Secondary), s.Width(s.Fill), s.TextAlign(s.Center), s.Padding(theme.XL, theme.PanelInset)).Role(ui.RoleStatus)
		})
	})
}

// Place 是一个文件的第二行：前面一段，一个点，再是它在哪。路径长了从开头截。
func Place(first func() string, path string) ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.Gap(theme.XS)).Children(func() {
		ui.Text(func() string { return first() + " ·" }).Style(theme.Note, theme.Figures, s.Shrink(0))
		ui.Text(path).Style(theme.Note, theme.OneLine, s.MinWidth(0)).TruncateStart()
	})
}

// entry 是一行：名字，底下是什么时候、多大、在哪。一组里头尾两行带圆角，拼起来是一整块底。
func entry(x slot, shelf Shelf, peek *Peek, now func() time.Time, icon func(string) string, all func() []File) {
	f := x.file
	corner := func(on bool) float32 {
		if on {
			return theme.RadiusCard
		}
		return 0
	}
	a, b := corner(x.first), corner(x.last)
	ui.Column().Style(s.Width(s.Fill), s.Background(theme.Group), s.Radius(a, a, b, b), s.Overflow(s.Clip)).Children(func() {
		if !x.first {
			kit.Rule(theme.MD + theme.IconTool.Size + theme.SM)
		}
		row := kit.Line(label(f), theme.RowTall, func() { Open(f, shelf) }, func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.Hair)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() { name(f, icon) })
				Place(func() string {
					if f.Gone {
						return locales.CommonGone()
					}
					return kit.When(f.At, now()) + " · " + kit.Bytes(f.Size)
				}, filepath.Dir(f.Path)).Style(s.Padding(0, 0, 0, theme.IconTool.Size+theme.SM))
			})
		})
		handle(row, f, shelf, peek, all, true)
		peek.row(f.ID, row)
	})
}
