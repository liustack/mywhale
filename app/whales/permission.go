package whales

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Permission 是它能改哪里的文件，什么时候先问你。
type Permission string

const (
	ReadOnly   Permission = "read-only" // 改什么都先问
	OwnFolders Permission = "own"       // 自己的和交出来的文件夹随便改，别处先问，新来的都是它
	Anywhere   Permission = "anywhere"  // 哪里都能改，不问
)

// Permissions 是能选的三档，从紧到松。
var Permissions = []Permission{ReadOnly, OwnFolders, Anywhere}

// Words 是这一档叫什么，和它到底能做什么。
func (p Permission) Words() (name, detail string) {
	switch p {
	case ReadOnly:
		return locales.PermissionRead(), locales.PermissionReadDetail()
	case OwnFolders:
		return locales.PermissionOwn(), locales.PermissionOwnDetail()
	case Anywhere:
		return locales.PermissionAnywhere(), locales.PermissionAnywhereDetail()
	}
	return "", ""
}

// PermissionRow 是右栏里挑它能改哪里的那一行：行尾写着这会儿是哪一档，每一档能做什么写在菜单里。
func (r *Roster) PermissionRow(id int64) {
	now := func() Permission { return r.Find(id).Permission }
	kit.Entry(theme.Row, func() { kit.Icon(kit.SymFolder, theme.IconRow, theme.Secondary) }, func() {
		ui.Text(locales.PermissionTitle).Style(theme.Body, theme.OneLine, s.Shrink(0))
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Justify(s.End)).Children(func() {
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
			}).Style(s.AlignSelf(s.Center))
		})
	})
}
