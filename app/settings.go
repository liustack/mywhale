package app

import (
	"slices"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/folders"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/models"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/app/spending"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Pane 是设置里的一页。空的是上次看的那一页。
type Pane string

const (
	PaneGeneral  Pane = "general"
	PaneFolders  Pane = "folders"
	PaneSpending Pane = "spending"
)

type paned struct {
	id    Pane
	title func() string
	icon  string
}

// panes 是顶上那一排标签，照该显示的顺序。名字和图标只在这里定。
var panes = []paned{
	{PaneGeneral, locales.SettingsGeneral, kit.SymSettings},
	{PaneFolders, locales.SettingsFolders, kit.SymFolder},
	{PaneSpending, locales.SettingsSpending, kit.SymSpending},
}

// paneAt 是一页排第几，不认得的是头一页。
func paneAt(p Pane) int {
	return max(slices.IndexFunc(panes, func(x paned) bool { return x.id == p }), 0)
}

// Settings 是设置窗口：应用自己的几项，很少改，全都当场生效。顶上三个标签，一页有多高窗口就多高。
// 鲸鱼用的技能和连接器各有自己的窗口。
type Settings struct {
	Summon *ui.Signal[ui.KeyShortcut] // 随时唤出窗口的快捷键
	Login  *ui.Signal[bool]           // 开机时打开
	Text   *ui.Signal[float32]        // 对话正文的字号，和主窗口是同一个
	// Language 是选定的语言，空的是跟随系统。Languages 是能选的，SetLanguage 当场换。
	// 选了什么由系统记着，和「系统设置」里给这个应用选的是同一个，所以这里不另存。
	Language    *ui.Signal[string]
	Languages   []string
	SetLanguage func(tag string)
	// Updates 是主窗口的更新，管自动更新的开关。
	Updates *updates.Desk
	// Finder 是访达右键菜单里那一项此刻的样子，nil 就没有这一行。SetFinder 拨它，返回拨完是什么样。
	// OpenFinder 带去系统设置里管它的那一页。
	Finder     *ui.Signal[FinderMenu]
	SetFinder  func(on bool) FinderMenu
	OpenFinder func() error
	// SetSummon 和 SetLogin 让改动生效，系统不答应就返回错误。
	SetSummon func(ui.KeyShortcut) error
	SetLogin  func(bool) error
	// Recording 在录快捷键的开始和结束各叫一次，好让系统先松开旧的那个。
	Recording func(on bool)
	// PickFolders 打开系统的选文件夹窗口，取消就是空的。不是在真窗口里就是 nil。
	PickFolders func() []string
	// Visit 去主窗口里的一头鲸鱼，task 不是 0 就停在那个后台任务跟前。没有主窗口就是 nil。
	Visit func(whale, task int64)
	// Title 在换了页的时候叫，窗口的标题跟着写是哪一页。
	Title func(string)
	// Fit 在换页、字号或者里面的东西变了的时候叫：窗口该多宽多高。没量出来之前不叫。
	Fit func(width, height float32)

	sv   Services
	at   *ui.Signal[int]
	pod  *ui.Signal[[]whales.Whale]
	keep func(i int)
}

// FinderMenu 是访达右键菜单里的「交给鲸鱼…」：开着没有，是不是刚才想拨却没拨成。
type FinderMenu struct{ On, Stuck bool }

// NewSettings 做一个设置窗口，要接的在返回以后再填。pane 是停在哪一页，换了页也写回去，和主窗口记的是同一个。
func NewSettings(sv Services, pane *ui.Signal[Pane]) *Settings {
	v := &Settings{sv: sv, at: ui.NewSignal(paneAt(pane.Peek())), pod: ui.NewSignalFunc(sv.Whales.Whales(), nil)}
	v.keep = func(i int) { pane.Set(panes[i].id) }
	return v
}

// Go 翻到一页，空的就停在上次那一页。
func (v *Settings) Go(p Pane) {
	if p != "" {
		v.at.Set(paneAt(p))
	}
}

// Name 是这会儿那一页的名字，开窗时的标题。
func (v *Settings) Name() string { return panes[v.at.Peek()].title() }

// View 画设置窗口。
func (v *Settings) View() {
	c := ui.Current()
	theme.ApplyAt(c, v.Text.Get)
	again := func() { c.Post(func() { v.pod.Set(v.sv.Whales.Whales()) }) }
	ui.OnCleanup(v.sv.Whales.Watch(again))
	again() // 关着的时候可能又多了一头
	name := func() string { return panes[v.at.Get()].title() }
	ui.Effect(func() {
		if title := name(); v.Title != nil {
			v.Title(title)
		}
	})
	ui.Watch(v.at.Get, func(i, _ int) { v.keep(i) })
	items := make([]kit.TabItem, len(panes))
	for i, p := range panes {
		items[i] = kit.TabItem{Icon: p.icon, Name: p.title}
	}
	high := ui.NewSignal[float32](0)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative), s.Background(theme.Canvas)).Children(func() {
		top := kit.Tabs(v.at, locales.SettingsLabel(), name, items).Size()
		kit.Pages(v.at, name, high, v.page)
		ui.Watch(func() ui.Size {
			return ui.Size{Width: theme.SettingsWide(v.Text.Get()), Height: top.Get().Height + high.Get()}
		}, func(now, _ ui.Size) {
			if v.Fit != nil && high.Peek() > 0 && top.Peek().Height > 0 {
				v.Fit(now.Width, now.Height)
			}
		})
		kit.Toasts(s.Of(s.Left(0), s.Right(0), s.Bottom(theme.MD)))
	})
}

func (v *Settings) page(i int) {
	switch panes[i].id {
	case PaneGeneral:
		v.general()
	case PaneFolders:
		folders.Page(v.sv.Folders, v.here, v.PickFolders)
	case PaneSpending:
		spending.Page(v.sv.Spending, spending.Around{Whales: v.pod.Get, Task: v.habit, Go: v.Visit})
	}
}

// general 是应用自己的几项。
func (v *Settings) general() {
	plain := func() string { return "" }
	kit.Group("", "", func() {
		kit.Setting(locales.GeneralLanguage(), plain, v.languages)
		kit.Rule(theme.MD)
		kit.Setting(locales.GeneralTextSize(), plain, func() { sizes(v.Text) })
	})
	kit.Group("", "", func() {
		kit.Setting(locales.GeneralSummon(), plain, func() {
			kit.ShortcutField(v.Summon, locales.GeneralSummon(), v.Recording, func() { kit.Tell(locales.CommonNotChanged(), v.SetSummon(v.Summon.Peek())) })
		})
		kit.Rule(theme.MD)
		kit.SwitchRow(locales.GeneralLogin(), "", v.Login.Get, func(on bool) error {
			if err := v.SetLogin(on); err != nil {
				return err
			}
			v.Login.Set(on)
			return nil
		})
		if v.Finder != nil {
			kit.Rule(theme.MD)
			v.finder()
		}
		if v.updating() {
			kit.Rule(theme.MD)
			kit.SwitchRow(locales.GeneralAutoUpdate(), "", v.Updates.Automatic, v.Updates.SetAutomatic)
		}
	})
	notices.Group(v.sv.Notices)
	models.Group(v.sv.Models)
}

// finder 是访达右键菜单那一行。系统没让拨的时候不放开关，写现在是什么样，给一颗去系统设置的按钮。
func (v *Settings) finder() {
	kit.Setting(locales.FinderTitle(), func() string {
		switch now := v.Finder.Get(); {
		case now.Stuck && now.On:
			return locales.FinderStillOn()
		case now.Stuck:
			return locales.FinderOff()
		}
		return locales.FinderDetail()
	}, func() {
		ui.Show(func() bool { return v.Finder.Get().Stuck }, func() {
			kit.Button(locales.CommonOpenSettings(), kit.Plain, func() { kit.Tell(locales.CommonNotOpened(), v.OpenFinder()) })
		}, func() {
			kit.Switch(func() bool { return v.Finder.Get().On }, locales.FinderTitle(), func(on bool) error {
				v.Finder.Set(v.SetFinder(on))
				return nil
			})
		})
	})
}

// here 是左栏里的那些。文件夹经谁交出去，看的是它们，花过的钱连归档了的一起算。
func (v *Settings) here() []whales.Whale { return whales.Here(v.pod.Get()) }

// habit 是最近一周做完的一件后台任务平均花多少。例行任务派出去的、没做完的不算。
func (v *Settings) habit() (mean int64) {
	since, n := v.sv.Now().AddDate(0, 0, -7), int64(0)
	for _, w := range v.pod.Get() {
		for _, t := range v.sv.Tasks.Tasks(w.ID) {
			if (t.Phase == tasks.Verified || t.Phase == tasks.Claimed) && !t.Ended.Before(since) && t.Spent > 0 && t.Origin.Routine == 0 {
				mean, n = mean+t.Spent, n+1
			}
		}
	}
	return mean / max(n, 1)
}

// updating 报告这里能不能更新，不能就没有那个开关。
func (v *Settings) updating() bool { return v.Updates != nil && ui.Untrack(v.Updates.Works) }

// languages 挑应用说哪种语言，每种都用它自己的话写，看不懂现在这种的人也找得到。
func (v *Settings) languages() {
	called := func(tag string) string {
		if tag == "" {
			return locales.GeneralLanguageSystem()
		}
		return i18n.Autonym(tag)
	}
	kit.PopUp(locales.GeneralLanguage(), func() string { return called(v.Language.Get()) }, func(m *ui.Menu) {
		pick := func(tag string) {
			kit.Pick(m, called(tag), v.Language.Peek() == tag, func() { v.Language.Set(tag); v.SetLanguage(tag) })
		}
		pick("")
		m.Separator()
		for _, tag := range v.Languages {
			pick(tag)
		}
	}).Style(s.AlignSelf(s.Center))
}

// sizes 是文字大小的几档。几个窗口的字当场跟着变，不用另给样子看。
func sizes(text *ui.Signal[float32]) {
	names := []func() string{locales.GeneralSizeSmall, locales.GeneralSizeStandard, locales.GeneralSizeLarge, locales.GeneralSizeLarger, locales.GeneralSizeLargest}
	kit.PopUp(locales.GeneralTextSize(), func() string { return names[slices.Index(theme.TextSizes, text.Get())]() }, func(m *ui.Menu) {
		for i, size := range theme.TextSizes {
			kit.Pick(m, names[i](), text.Peek() == size, func() { text.Set(size) })
		}
	}).Style(s.AlignSelf(s.Center))
}
