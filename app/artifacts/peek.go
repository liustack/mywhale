package artifacts

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
)

// Peek 是快速查看：空格看一眼，不打开别的应用。整个窗口共用一个。
type Peek struct {
	// Show 打开系统的快速查看，从 from 说的位置长出来，关掉时缩回去。
	// 不在真窗口里就是 nil。
	Show func(paths []string, at int, from func(i int) (ui.Rect, bool)) error

	// Visit 去对话里交它的那一条，nil 就没有这个入口。
	Visit func(entry int64)

	rows map[int64]ui.Element // 右栏里画着的每一个，翻到哪个就缩回哪个
	at   int64                // 键盘停在哪一个上，没有就是 0
}

// Latest 从键盘停着的那一个看起，没停在产物上就看最新的。
func (k *Peek) Latest(all []File) {
	if len(all) == 0 {
		return
	}
	id := all[0].ID
	if slices.ContainsFunc(all, func(f File) bool { return f.ID == k.at }) {
		id = k.at
	}
	k.Open(all, id, ui.Element{})
}

// row 记下右栏里的一行，这一行没了就忘掉。
func (k *Peek) row(id int64, el ui.Element) {
	if k.rows == nil {
		k.rows = map[int64]ui.Element{}
	}
	k.rows[id] = el
	ui.OnCleanup(func() {
		if k.rows[id] == el {
			delete(k.rows, id)
		}
	})
}

// Ready 报告这会儿能不能快速查看。
func (k *Peek) Ready() bool { return k.Show != nil }

// Open 从 id 那一个看起，左右键翻同一头鲸鱼的别的产物。from 是它在界面上的那一块，零值就找右栏里的。
func (k *Peek) Open(all []File, id int64, from ui.Element) {
	at := slices.IndexFunc(all, func(f File) bool { return f.ID == id })
	if at < 0 || k.Show == nil {
		return
	}
	paths := make([]string, len(all))
	for i, f := range all {
		paths[i] = f.local()
	}
	// 别的不在了就跳过它们，要看的这一个不在了才说。
	if _, err := os.Stat(paths[at]); err != nil {
		gone(all[at], err)
		return
	}
	keep := slices.DeleteFunc(seq(len(all)), func(i int) bool { _, err := os.Stat(paths[i]); return err != nil })
	some := make([]string, len(keep))
	for i, j := range keep {
		some[i] = paths[j]
	}
	err := k.Show(some, slices.Index(keep, at), func(i int) (ui.Rect, bool) {
		f := all[keep[i]]
		if f.ID == id && from != (ui.Element{}) {
			return from.Bounds(), true
		}
		row, ok := k.rows[f.ID]
		if !ok {
			return ui.Rect{}, false
		}
		return row.Bounds(), true
	})
	if err != nil {
		gone(all[at], err)
	}
}

func seq(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// local 是它在这台电脑上的完整路径。Path 可能写成 ~ 开头。
func (f File) local() string {
	rest, ok := strings.CutPrefix(f.Path, "~/")
	if !ok {
		return f.Path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return f.Path // 系统没说家在哪，后面找不到文件时会说出来
	}
	return filepath.Join(home, rest)
}

// Open 打开一个产物。已经知道不在了的，直说。
func Open(f File, shelf Shelf) {
	if f.Gone {
		gone(f, fs.ErrNotExist)
		return
	}
	kit.Tell(locales.CommonNotOpened(), shelf.Open(f.ID))
}

// gone 说这个文件用不了，多半是被挪走或删掉了。
func gone(f File, err error) {
	t := ui.Toast{Title: locales.FilesCantOpen(f.Name), Description: err.Error(), Timeout: 5 * time.Second}
	if errors.Is(err, fs.ErrNotExist) {
		t.Title, t.Description = locales.FilesCantFind(f.Name), locales.FilesCantFindDetail()
	}
	ui.Current().AddToast(t)
}

// Handle 让一块界面当一个产物用：空格快速查看，能拖出去，右键有全部动作。
// 点一下和回车打开它，归那块界面自己写。all 是一起翻的那些。
func Handle(el ui.Element, f File, shelf Shelf, k *Peek, all func() []File) {
	handle(el, f, shelf, k, all, false)
}

// handle 同 Handle，listed 是在右栏里列着的，菜单里多一项去对话里看。
func handle(el ui.Element, f File, shelf Shelf, k *Peek, all func() []File, listed bool) {
	visit := func(m *ui.Menu) {
		if listed && f.Entry != 0 && k.Visit != nil {
			m.Item(locales.FilesGoChat()).Icon(kit.MenuIcon("text.bubble")).OnClick(func() { k.Visit(f.Entry) })
		}
	}
	if f.Gone { // 不在了，看不了也拖不走
		el.ContextMenu(visit)
		return
	}
	look := func() { k.Open(all(), f.ID, el) }
	el.OnKey(func(ev ui.KeyEvent) bool {
		if ev.Key != ui.KeySpace || ev.Mods != 0 || !k.Ready() {
			return false
		}
		look()
		return true
	})
	ui.Effect(func() {
		if el.Focused() {
			k.at = f.ID
		} else if k.at == f.ID {
			k.at = 0
		}
	})
	el.DragDataFrom(func() transfer.Data {
		path := f.local()
		if _, err := os.Stat(path); err != nil {
			gone(f, err)
			return transfer.Data{}
		}
		data, err := transfer.FileData(path)
		if err != nil {
			gone(f, err)
		}
		return data
	})
	el.ContextMenu(func(m *ui.Menu) {
		m.Item(locales.FilesOpen()).Icon(kit.MenuIcon("arrow.up.forward.app")).OnClick(func() { kit.Tell(locales.CommonNotOpened(), shelf.Open(f.ID)) })
		if k.Ready() {
			m.Item(locales.FilesPeek()).Icon(kit.MenuIcon("eye")).OnClick(look)
		}
		m.Item(locales.FilesReveal()).Icon(kit.MenuIcon("folder")).OnClick(func() { kit.Tell(locales.CommonNotOpened(), shelf.Reveal(f.ID)) })
		visit(m)
	})
}
