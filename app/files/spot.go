package files

import (
	"os"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Spot 是画着一个文件的一处。画它的时候去盘上查一眼，查到了自己变。
type Spot struct {
	File
	k   *Peek
	now *ui.Signal[Sight]
}

// Spot 在画一个文件的地方叫。
func (k *Peek) Spot(f File) *Spot {
	p := &Spot{File: f, k: k, now: ui.NewSignal(Sight{})}
	if k.spots == nil {
		k.spots = map[*Spot]bool{}
	}
	k.spots[p] = true
	ui.OnCleanup(func() { delete(k.spots, p) })
	c, path := ui.Current(), p.local()
	k.aside(func() {
		got := sight(path)
		c.Post(func() {
			if k.spots[p] {
				p.now.Set(got)
			}
		})
	})
	return p
}

// Now 是查到的样子。绑定里读会跟着变。
func (p *Spot) Now() Sight { return p.now.Get() }

// Missing 报告它是不是不在了。
func (p *Spot) Missing() bool {
	if now := p.now.Get(); now.Known {
		return !now.Here
	}
	return p.Gone
}

// Icon 是它的图标，不在了的变淡。
func (p *Spot) Icon(name string) {
	ui.DynamicOn(p.Missing, func(gone bool) {
		ink := theme.Secondary
		if gone {
			ink = theme.Tertiary
		}
		kit.Icon(name, theme.IconBar, ink)
	})
}

// Title 是它的名字，写成一行，太长的收中间。不在了的变淡。
func (p *Spot) Title() ui.Element {
	return ui.Text(p.Name).Style(theme.Body, theme.OneLine, s.MinWidth(0), s.TextColor(func() s.Color {
		if p.Missing() {
			return theme.Secondary
		}
		return theme.Label
	})).TruncateMiddle()
}

// starts 报告打开它会不会跑起来。还没查到时先看后缀。
func (p *Spot) starts() bool { return p.now.Get().Runs || among(runs, p.Path) }

// Label 是读屏念的：点一下会怎样，是哪个文件。
func (p *Spot) Label() string {
	switch {
	case p.Missing():
		return locales.CommonAbsent(p.Name)
	case p.starts():
		return locales.FilesRevealNamed(p.Name)
	}
	return locales.FilesPeekNamed(p.Name)
}

// Handle 让一颗按钮当这个文件用：点一下、按空格和回车都是就地看，能拖出去，右键有全部动作。
// all 是一起翻的那些。
func (p *Spot) Handle(el ui.Element, all func() []File) ui.Element {
	k, path := p.k, p.local()
	look := func() { k.Look(p.File, all(), el) }
	el.Label(p.Label).OnClick(look)
	if k.drawn == nil {
		k.drawn = map[string][]ui.Element{}
	}
	k.drawn[path] = append(k.drawn[path], el)
	ui.OnCleanup(func() {
		k.drawn[path] = slices.DeleteFunc(k.drawn[path], func(x ui.Element) bool { return x == el })
		if len(k.drawn[path]) == 0 {
			delete(k.drawn, path)
		}
		if k.onSpot == p {
			k.on, k.onSpot = nil, nil
		}
	})
	ui.Effect(func() {
		if el.Focused() {
			k.on, k.onSpot = look, p
		} else if k.onSpot == p {
			k.on, k.onSpot = nil, nil
		}
	})
	el.DragDataFrom(p.data)
	return p.Menu(el, all)
}

// data 是拖出去和拷贝的内容，就是这个文件。不在了就说。
func (p *Spot) data() transfer.Data {
	path := p.local()
	_, err := os.Stat(path)
	if err == nil {
		var data transfer.Data
		if data, err = transfer.FileData(path); err == nil {
			return data
		}
	}
	p.k.missed(p.File, err)
	return transfer.Data{}
}

// Menu 只给右键的动作，点一下归那块界面自己。
func (p *Spot) Menu(el ui.Element, all func() []File) ui.Element {
	return el.ContextMenu(func(m *ui.Menu) { ui.Untrack(func() struct{} { p.Items(m, el, all()); return struct{}{} }) })
}

// Items 往菜单里放全部动作。不在了的只剩去对话里看。
func (p *Spot) Items(m *ui.Menu, el ui.Element, all []File) {
	k := p.k
	if !p.Missing() {
		if !p.starts() {
			if k.Ready() {
				m.Item(locales.FilesPeek()).Icon(kit.MenuIcon("eye")).OnClick(func() { k.Look(p.File, all, el) })
			}
			if k.Open != nil {
				m.Item(locales.FilesOpen()).Icon(kit.MenuIcon("arrow.up.forward.app")).OnClick(func() { k.open(p.File) })
			}
		}
		if k.Reveal != nil {
			m.Item(locales.FilesReveal()).Icon(kit.MenuIcon("folder")).OnClick(func() { k.check(p.File, func() func(Sight) { return func(Sight) { k.reveal(p.File) } }) })
		}
		m.Separator()
		m.Item(locales.FilesCopy()).Icon(kit.MenuIcon("document.on.document")).OnClick(func() {
			if data := p.data(); len(data.Items()) > 0 {
				ui.Current().Clipboard().SetData(data)
			}
		})
		m.Item(locales.FilesCopyPath()).Icon(kit.MenuIcon("link")).OnClick(func() { ui.Current().WriteClipboard(p.local()) })
	}
	if p.Visit != nil {
		if !p.Missing() {
			m.Separator()
		}
		m.Item(locales.FilesGoChat()).Icon(kit.MenuIcon("text.bubble")).OnClick(p.Visit)
	}
}
