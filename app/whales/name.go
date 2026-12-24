package whales

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Naming 是新鲸鱼和改名共用的小窗口：只问名字，头像跟着名字变。
type Naming struct {
	Open *ui.Signal[bool]
	Name *ui.Signal[string]
	id   int64 // 0 是新鲸鱼
	look Look  // 改名时长相不变
}

// NewNaming 做一个关着的。
func NewNaming() *Naming { return &Naming{Open: ui.NewSignal(false), Name: ui.NewSignal("")} }

// New 开始起一头新鲸鱼的名字，Rename 改一头已有的。
func (n *Naming) New()           { n.id, n.look = 0, Look{}; n.Name.Set(""); n.Open.Set(true) }
func (n *Naming) Rename(k Whale) { n.id, n.look = k.ID, k.Look; n.Name.Set(k.Name); n.Open.Set(true) }

// NameDialog 画这个窗口，done 收到定下来的那头。
func NameDialog(n *Naming, r *Roster, done func(id int64)) {
	kit.Dialog(n.Open, theme.SheetSmall, func(panel ui.Element) {
		name := func() string { return strings.TrimSpace(n.Name.Get()) }
		failed := ui.NewSignal("")
		look := func(name string) Look {
			if n.id != 0 {
				return n.look
			}
			return NewLook(name, ui.Untrack(r.Looks))
		}
		settle := func() {
			got := strings.TrimSpace(n.Name.Peek())
			if got == "" {
				return
			}
			id := n.id
			var err error
			if id == 0 {
				var k Whale
				k, err = r.Pod.Create(got, "", look(got))
				id = k.ID
			} else {
				err = r.Pod.Rename(id, got)
			}
			if err != nil {
				failed.Set(err.Error())
				return
			}
			n.Open.Set(false)
			done(id)
		}
		title, verb := "新鲸鱼", "创建"
		if n.id != 0 {
			title, verb = "改名", "改名"
		}
		panel.Style(s.Align(s.Center), s.Gap(theme.LG))
		ui.DynamicOn(func() string { return name() }, func(now string) {
			Face(look(now), now, func() State {
				if now == "" {
					return Blocked
				}
				return Idle
			}, theme.FaceHero)
		})
		ui.Text(title).Style(theme.Title).Role(ui.RoleHeading)
		ui.Column().Style(s.Width(s.Fill), s.Gap(theme.XS)).Children(func() {
			kit.Field(n.Name, "它叫什么").MaxLength(20).OnSubmit(settle).Label("名字").AutoFocus().Style(s.TextAlign(s.Center), s.Width(s.Fill))
			ui.Show(func() bool { return failed.Get() != "" }, func() {
				ui.Text(failed).Style(theme.Small, s.TextColor(theme.Coral)).Role(ui.RoleAlert)
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Justify(s.End)).Children(func() {
			kit.Button("取消", "", kit.Plain, func() { n.Open.Set(false) }).Style(s.Grow(1))
			kit.Button(verb, "", kit.Prominent, settle).Style(s.Grow(1)).Disabled(func() bool { return name() == "" })
		})
	})
}
