package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Library 是放一批东西的一个窗口，技能和连接器各开一个。它比窗口长命，关了再开还停在上次那一个，
// 写到一半的能接着写。
type Library struct {
	Name func() string // 窗口的标题
	// Title 在标题该换了的时候叫，换了语言会换。
	Title func(string)

	sv   Services
	text *ui.Signal[float32] // 正文的字号，和主窗口是同一个
	pod  *ui.Signal[[]whales.Whale]
	body func()
}

func newLibrary(sv Services, text *ui.Signal[float32], name func() string) *Library {
	return &Library{Name: name, sv: sv, text: text, pod: ui.NewSignalFunc(sv.Whales.Whales(), nil)}
}

// Unsaved 报告有没有写了没存、走之前要问的，在主线程上叫。连接器的没有：填到一半走了，回来给一条提示接着填。
func (v *Library) Unsaved() bool { return false }

// Leave 是要关窗口或者退出了，能走了就做 then。
func (v *Library) Leave(then func()) { then() }

// here 是左栏里的那些，谁能用挑的是它们。
func (v *Library) here() []whales.Whale { return whales.Here(v.pod.Get()) }

// View 画这个窗口。
func (v *Library) View() {
	c := ui.Current()
	theme.ApplyAt(c, v.text.Get)
	again := func() { c.Post(func() { v.pod.Set(v.sv.Whales.Whales()) }) }
	ui.OnCleanup(v.sv.Whales.Watch(again))
	again() // 关着的时候可能又多了一头
	ui.Effect(func() {
		if name := v.Name(); v.Title != nil {
			v.Title(name)
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Children(func() {
		v.body()
		kit.Toasts(s.Of(s.Left(0), s.Right(0), s.Bottom(theme.MD)))
	})
}

// SkillsWindow 是技能窗口。
type SkillsWindow struct {
	*Library
	cupboard *skills.Cupboard
	// Card 去主窗口里一份写好的草稿的卡片，Talk 去主窗口的对话里的一处。真窗口里才接上。
	Card func(skills.Draft)
	Talk func(skills.Place)
}

// NewSkillsWindow 做一个。
func NewSkillsWindow(sv Services, text *ui.Signal[float32]) *SkillsWindow {
	v := newLibrary(sv, text, locales.SettingsSkills)
	k := &SkillsWindow{Library: v}
	k.cupboard = skills.NewCupboard(sv.Skills, skills.Doors{Pod: v.pod.Get, Card: func(d skills.Draft) { k.Card(d) }, Talk: func(p skills.Place) { k.Talk(p) }})
	v.body = k.cupboard.View
	return k
}

// Show 停在一个技能上，或者去教一件事，窗口开没开都能叫。
func (v *SkillsWindow) Show(at skills.At) { v.cupboard.Show(at) }

// Unsaved 和 Leave 同 Library，说的是正就地改着的那个技能。
func (v *SkillsWindow) Unsaved() bool     { return v.cupboard.Unsaved() }
func (v *SkillsWindow) Leave(then func()) { v.cupboard.Leave(then) }

// Closed 在窗口关了以后叫，开着的小窗口跟着关。
func (v *SkillsWindow) Closed() { v.cupboard.Closed() }

// ConnectorsWindow 是连接器窗口，自带的也在里面。
type ConnectorsWindow struct {
	*Library
	sockets *connectors.Sockets
}

// NewConnectorsWindow 做一个。
func NewConnectorsWindow(sv Services, text *ui.Signal[float32]) *ConnectorsWindow {
	v := newLibrary(sv, text, locales.SettingsConnectors)
	k := connectors.NewSockets(sv.Connectors, sv.Diaries, v.here, sv.Now, func() { computer.Page(sv.Computer, v.here) })
	v.body = k.View
	return &ConnectorsWindow{v, k}
}

// Show 停在一个连接器或自带的一样上，或者弹出表单新接一个，窗口开没开都能叫。
func (v *ConnectorsWindow) Show(at connectors.At) { v.sockets.Show(at) }

// Closed 在窗口关了以后叫，开着的表单跟着关。
func (v *ConnectorsWindow) Closed() { v.sockets.Closed() }
