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

// Library 是放一批东西的一个窗口，技能和连接器各开一个。它比窗口长命，关了再开还停在上次那一个。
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

// Closed 在窗口关了以后叫，开着的小窗口要跟着关。
func (v *Library) Closed() {}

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
	// Card 去主窗口里一份写好的草稿的卡片，Talk 去主窗口的对话里的一处，Reveal 在访达里显示。真窗口里才接上。
	Card   func(skills.Draft)
	Talk   func(skills.Place)
	Reveal func(path string) error
}

// NewSkillsWindow 做一个。
func NewSkillsWindow(sv Services, text *ui.Signal[float32]) *SkillsWindow {
	v := newLibrary(sv, text, locales.SettingsSkills)
	k := &SkillsWindow{Library: v}
	k.cupboard = skills.NewCupboard(sv.Skills, skills.Doors{Pod: v.pod.Get, Card: func(d skills.Draft) { k.Card(d) }, Talk: func(p skills.Place) { k.Talk(p) }, Reveal: func(path string) error { return k.Reveal(path) }})
	v.body = k.cupboard.View
	return k
}

// Show 停在一个技能或一份草稿上，窗口开没开都能叫。
func (v *SkillsWindow) Show(at skills.At) { v.cupboard.Show(at) }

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
