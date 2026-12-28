package whales

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Permission 是它的支线能改你的哪些文件夹，什么时候先问你。它自己的那个文件夹不在这里说：
// 后两档不用问就能改，「都先问」的改那里也先问。
type Permission string

const (
	ReadOnly   Permission = "read-only" // 都先问，改什么都问一遍
	OwnFolders Permission = "own"       // 加给它的那几个随便改，别处先问，新来的都是它
	Anywhere   Permission = "anywhere"  // 哪里都能改，不问
)

// Permissions 是能选的三档，从紧到松。
var Permissions = []Permission{ReadOnly, OwnFolders, Anywhere}

// Words 是这一档叫什么，和它到底能做什么。
func (p Permission) Words() (name, detail string) {
	switch p {
	case ReadOnly:
		return locales.PermissionNone(), locales.PermissionNoneDetail()
	case OwnFolders:
		return locales.PermissionSome(), locales.PermissionSomeDetail()
	case Anywhere:
		return locales.PermissionAll(), locales.PermissionAllDetail()
	}
	return "", ""
}

// PermissionRow 是右栏「高级」里挑它能改你哪些文件夹的那一格：名字长，菜单放在它底下。每一档能做什么写在菜单里。
func (r *Roster) PermissionRow(id int64) {
	now := func() Permission { return r.Find(id).Permission }
	kit.Entry(theme.Row, func() {}, func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.XS)).Children(func() {
			ui.Text(locales.PermissionTitle).Style(theme.Body)
			kit.PopUp(locales.PermissionTitle(), func() string { name, _ := now().Words(); return name }, func(m *ui.Menu) {
				on := ui.Untrack(now)
				for _, p := range Permissions {
					name, detail := p.Words()
					kit.Pick(m, name, p == on, func() {
						if p != ui.Untrack(now) {
							kit.Tell(locales.CommonNotChanged(), r.Pod.SetPermission(id, p))
						}
					}).Subtitle(detail)
				}
			})
		})
	})
}
