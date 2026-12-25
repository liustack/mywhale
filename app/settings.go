package app

import (
	"slices"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/folders"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/app/skills"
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
	PaneGeneral    Pane = "general"
	PaneNotices    Pane = "notices"
	PaneSpending   Pane = "spending"
	PaneSkills     Pane = "skills"
	PaneConnectors Pane = "connectors"
	PaneBrowser    Pane = "browser"
	PaneComputer   Pane = "computer"
	PaneFolders    Pane = "folders"
)

// panes 是左边那一列，照该显示的顺序。名字和图标只在这里定，菜单也从这里取。
// icon 是菜单里的线条图标，sign 和 ground 是左栏方块里的实心符号和底色。
// 没有 id 的是一组的标题。
var panes = []struct {
	id     Pane
	title  func() string
	icon   string
	sign   string
	ground s.Color
}{
	{PaneGeneral, locales.SettingsGeneral, "gearshape", "gear", theme.TileGray},
	{PaneNotices, locales.SettingsNotices, "bell", "bell.badge.fill", theme.TilePurple},
	{PaneSpending, locales.SettingsSpending, "chart.bar", "chart.bar.fill", theme.TileBlue},
	{"", locales.SettingsWhalesHeading, "", "", s.Transparent},
	{PaneSkills, locales.SettingsSkills, "book.closed", "book.closed.fill", theme.TileIndigo},
	{PaneConnectors, locales.SettingsConnectors, "powerplug", "powerplug.fill", theme.TileGray},
	{PaneBrowser, locales.SettingsBrowser, "globe", "globe", theme.TileBlue},
	{PaneComputer, locales.SettingsComputer, "cursorarrow.click", "cursorarrow", theme.TileGray},
	{PaneFolders, locales.SettingsFolders, "folder", "folder.fill", theme.TileCyan},
}

// Settings 是设置窗口：应用自己的几项，和给鲸鱼用的东西的总库。某头鲸鱼正用着什么，
// 在它自己的右栏里看。它比窗口长命，关了再开还停在上次那一页，写到一半的也还在。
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
	// SetSummon 和 SetLogin 让改动生效，系统不答应就返回错误。
	SetSummon func(ui.KeyShortcut) error
	SetLogin  func(bool) error
	// Recording 在录快捷键的开始和结束各叫一次，好让系统先松开旧的那个。
	Recording func(on bool)
	// PickFiles、PickFolders 打开系统的选择窗口，取消就是空的。不是在真窗口里就是 nil。
	PickFiles, PickFolders func() []string
	// Visit 去主窗口里的一头鲸鱼，task 不是 0 就停在那件长活跟前。没有主窗口就是 nil。
	Visit func(whale, task int64)
	// Title 在换了页的时候叫，窗口的标题跟着写是哪一页。
	Title func(string)
	// Fit 在字号变了的时候叫：窗口该多宽，右边那条边往右挪多少。
	Fit func(width, right float32)

	sv    Services
	at    *ui.Signal[Pane]
	pod   *ui.Signal[[]whales.Whale]
	pages map[Pane]*kit.Page

	cupboard *skills.Cupboard
	sockets  *connectors.Sockets
}

// NewSettings 做一个设置窗口，要接的在返回以后再填。
func NewSettings(sv Services) *Settings {
	return &Settings{sv: sv, at: ui.NewSignal(PaneGeneral), pod: ui.NewSignalFunc(sv.Whales.Whales(), nil)}
}

// Go 翻到一页，空的就停在上次那一页。
func (v *Settings) Go(p Pane) {
	if p != "" {
		v.at.Set(p)
	}
}

// Name 是这会儿那一页的名字，开窗时的标题。
func (v *Settings) Name() string { return panes[v.row()].title() }

func (v *Settings) build() {
	if v.pages != nil {
		return
	}
	v.cupboard = skills.NewCupboard(v.sv.Skills, v.pod.Get, v.sv.Now, v.PickFiles)
	v.sockets = connectors.NewSockets(v.sv.Connectors, v.pod.Get, v.sv.Now)
	v.pages = map[Pane]*kit.Page{
		PaneGeneral: v.general(), PaneNotices: notices.Page(v.sv.Notices), PaneSpending: spending.Page(v.sv.Spending, spending.Around{Whales: v.pod.Get, Habit: v.habit, Go: v.Visit}),
		PaneSkills: v.cupboard.Page(), PaneConnectors: v.sockets.Page(), PaneBrowser: v.sockets.BrowserPage(),
		PaneComputer: computer.Page(v.sv.Computer, v.pod.Get), PaneFolders: folders.Page(v.sv.Folders, v.pod.Get, v.PickFolders),
	}
}

// View 画设置窗口。
func (v *Settings) View() {
	c := ui.Current()
	theme.ApplyAt(c, v.Text.Get)
	ui.Watch(v.Text.Get, v.fit)
	v.build()
	again := func() { c.Post(func() { v.pod.Set(v.sv.Whales.Whales()) }) }
	ui.OnCleanup(v.sv.Whales.Watch(again))
	again() // 关着的时候可能又多了一头
	for _, p := range v.pages {
		if p.Follow != nil {
			p.Follow()
		}
	}
	page := func() *kit.Page { return v.pages[v.at.Get()] }
	ui.Effect(func() {
		if title := page().Title(); v.Title != nil {
			v.Title(title)
		}
	})
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas)).Children(func() {
		v.side()
		ui.Box().Style(s.Width(theme.Line), s.Height(s.Fill), s.Background(theme.Separator), s.Shrink(0))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Position(s.Relative)).Children(func() {
			ui.DynamicOn(v.at.Get, func(p Pane) { v.pages[p].Body() })
			ui.DynamicOn(v.at.Get, func(p Pane) { v.bar(v.pages[p]) })
			kit.Toasts(s.Of(s.Left(func() float32 { return theme.SettingsSide*theme.Ratio() + theme.Line }), s.Right(0), s.Bottom(theme.MD)))
		})
	})
}

// bar 是一页顶上的工具栏，和标题栏是同一条：退回去、这是哪一页、这一页能做的那件事。
func (v *Settings) bar(p *kit.Page) {
	deep := p.Deep
	if deep == nil {
		deep = func() bool { return false }
	}
	back := func() {
		if ui.Untrack(deep) {
			p.Back()
		}
	}
	ui.Shortcut(ui.Cmd, ui.KeyBracketLeft, back)
	ui.Shortcut(0, ui.KeyEscape, back)
	ui.Row().DragWindow().Style(s.Position(s.Absolute), s.ZIndex(1), s.Top(0), s.Left(0), s.Right(0), s.Height(theme.BarHeight), s.Padding(0, theme.LG), s.Gap(theme.XS), s.Align(s.Center), kit.Recede()).Children(func() {
		ui.Show(deep, func() {
			kit.Hinted(kit.IconButton("chevron.left", locales.CommonBack(), back), locales.CommonBack, ui.Cmd, ui.KeyBracketLeft).Style(s.Margin(0, 0, 0, -theme.SM))
		})
		ui.Text(p.Title).Style(theme.PageTitle, theme.OneLine, s.Grow(1), s.MinWidth(0), s.Dynamic(func() s.Attr {
			if deep() {
				return s.PaddingLeft(0)
			}
			return s.PaddingLeft(theme.MD) // 和组标题、行里的字同一条线
		})).Role(ui.RoleHeading)
		if p.Action != nil {
			p.Action()
		}
	})
}

// side 是左边那一列。上下键换页。选中的那行，键盘在这一列时是强调色底白字，在别处时是灰的。
func (v *Settings) side() {
	active := ui.Current().WindowActive()
	ui.Column().Style(s.Width(theme.Pt(theme.SettingsSide)), s.Height(s.Fill), s.Shrink(0), s.Padding(0, theme.SidebarInset, theme.SM, theme.SidebarInset), s.Background(func() s.Color {
		if active.Get() {
			return theme.Sidebar
		}
		return theme.SidebarBehind
	})).Children(func() {
		ui.Row().DragWindow().Style(s.Width(s.Fill), s.Height(theme.BarHeight), s.Shrink(0))
		rows := make([]int, len(panes))
		for i := range rows {
			rows[i] = i
		}
		at := ui.NewSignal(v.row())
		ui.Watch(v.at.Get, func(Pane, Pane) { at.Set(v.row()) })
		ui.Watch(at.Get, func(i, _ int) {
			if panes[i].id != "" {
				v.at.Set(panes[i].id)
			}
		})
		trouble := func(i int) bool {
			p := v.pages[panes[i].id]
			return p != nil && p.Trouble != nil && p.Trouble()
		}
		list := ui.List(func() []int { return rows }, func(i int) int { return i }, func(i int, row ui.ListRow) {
			p := panes[i]
			lead := s.Padding(0, theme.SidebarLead-theme.SidebarInset)
			if p.id == "" {
				ui.Text(p.title).Style(theme.Note, lead, s.PaddingBottom(theme.XS)).Role(ui.RoleHeading)
				row.Element().Style(s.Justify(s.End), s.Align(s.Start))
				return
			}
			ink := func() s.Color {
				if row.Focused() {
					return theme.OnAccent
				}
				return theme.Label
			}
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(theme.RadiusRow), lead, s.Gap(theme.SM), s.Align(s.Center), s.Background(kit.Picked(row.Selected, row.Focused))).Children(func() {
				ui.Box().Style(s.Width(theme.Pt(theme.LeadBox)), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(func() {
					kit.Tile(p.sign, p.ground)
				})
				ui.Text(p.title).Style(theme.Body, theme.OneLine, s.Grow(1), s.TextColor(ink))
				ui.DynamicOn(func() [2]bool { return [2]bool{trouble(i), row.Focused()} }, func(on [2]bool) {
					switch {
					case on[0] && on[1]:
						kit.Icon(kit.Fault, theme.IconNote, theme.OnAccent)
					case on[0]:
						kit.Icon(kit.Fault, theme.IconNote, theme.Bad)
					}
				})
			})
		}).Header(func(i int) bool { return panes[i].id == "" }).Select(at).SelectionColor(s.Transparent).
			RowLabel(func(i int) string {
				if trouble(i) {
					return kit.Say(panes[i].title(), locales.SettingsTrouble())
				}
				return panes[i].title()
			}).
			RowStyle(s.Of(s.Radius(theme.RadiusRow), s.Justify(s.Center))).
			RowHeight(theme.TrayRow)
		ui.Effect(func() { list.RowHeight(theme.TrayRow * theme.Ratio()) })
		// 选中那行是强调色还是灰的，已经说了键盘在不在这里，不再给整列画框。
		list.Label(locales.SettingsLabel).AutoFocus().FocusRing(false).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	})
}

func (v *Settings) row() int {
	at := v.at.Peek()
	for i, p := range panes {
		if p.id == at {
			return i
		}
	}
	return 0
}

// general 是应用自己的几项，很少改。
func (v *Settings) general() *kit.Page {
	at := ui.NewScrollState()
	return &kit.Page{Title: locales.SettingsGeneral, Body: func() {
		row := func(title func() string, fn func()) {
			kit.Still(theme.Row, func() {
				ui.Text(title).Style(theme.Body, s.Grow(1))
				fn()
			})
		}
		kit.Leaf(at, locales.SettingsGeneral(), func() {
			kit.Group("", "", func() {
				row(locales.GeneralLanguage, v.languages)
				kit.Rule(theme.MD)
				row(locales.GeneralTextSize, func() { sizes(v.Text) })
			})
			kit.Group("", "", func() {
				row(locales.GeneralSummon, func() {
					kit.ShortcutField(v.Summon, locales.GeneralSummon(), v.Recording, func() { kit.Tell(locales.CommonNotChanged(), v.SetSummon(v.Summon.Peek())) })
				})
				kit.Rule(theme.MD)
				row(locales.GeneralLogin, func() {
					kit.Switch(v.Login.Get, locales.GeneralLogin(), func(on bool) error {
						if err := v.SetLogin(on); err != nil {
							return err
						}
						v.Login.Set(on)
						return nil
					})
				})
				if v.updating() {
					kit.Rule(theme.MD)
					row(locales.GeneralAutoUpdate, func() { kit.Switch(v.Updates.Automatic, locales.GeneralAutoUpdate(), v.Updates.SetAutomatic) })
				}
			})
		})
	}}
}

// habit 是最近一周平常花多少。例行任务派出去的那件长活算例行任务的。没做完的不算，花多少不作数。
func (v *Settings) habit() spending.Habit {
	since := v.sv.Now().AddDate(0, 0, -7)
	var task, run []int64
	for _, w := range v.pod.Get() {
		for _, t := range v.sv.Tasks.Tasks(w.ID) {
			switch {
			case t.Phase != tasks.Verified && t.Phase != tasks.Claimed || t.Ended.Before(since) || t.Spent <= 0:
			case t.Origin.Routine != 0:
				run = append(run, t.Spent)
			default:
				task = append(task, t.Spent)
			}
		}
	}
	mean := func(all []int64) (sum int64) {
		for _, n := range all {
			sum += n
		}
		return sum / int64(max(len(all), 1))
	}
	return spending.Habit{Task: mean(task), Run: mean(run)}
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

// sizes 是文字大小的几档。两个窗口的字当场跟着变，不用另给样子看。
func sizes(text *ui.Signal[float32]) {
	at := ui.NewSignal(slices.Index(theme.TextSizes, text.Peek()))
	ui.Watch(text.Get, func(now, _ float32) { at.Set(slices.Index(theme.TextSizes, now)) })
	ui.Watch(at.Get, func(now, _ int) { text.Set(theme.TextSizes[now]) })
	kit.Segments(at, locales.GeneralTextSize(), locales.GeneralSizeSmall(), locales.GeneralSizeStandard(), locales.GeneralSizeLarge(), locales.GeneralSizeLarger(), locales.GeneralSizeLargest()).Style(s.Width(theme.Pt(sizeWidth * float32(len(theme.TextSizes)))))
}

// sizeWidth 是文字大小那几段一段多宽，放得下英文最长的那个词。
const sizeWidth float32 = 72

// fit 让窗口跟着字变宽变窄。正看着「通用」，多半是刚点了某一档，那一档要留在鼠标底下：
// 它离右边多远算得出来，变了多少，右边就让出多少。别的时候左边不动。
func (v *Settings) fit(now, was float32) {
	if v.Fit == nil {
		return
	}
	right := theme.SettingsWide(now) - theme.SettingsWide(was)
	if v.at.Peek() == PaneGeneral {
		past := float32(len(theme.TextSizes)-slices.Index(theme.TextSizes, now)) - 0.5 // 它和它右边的一共几段
		right = past * sizeWidth * (now - was) / theme.SizeBody
	}
	v.Fit(theme.SettingsWide(now), right)
}
