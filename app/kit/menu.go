package kit

import (
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sfsymbols"
)

var menuIcons sync.Map // 名字到 *mygo.MenuIcon

// MenuIcon 是菜单里的图标，名字和 Icon 用的是同一套。系统符号由系统按菜单的字来画，
// 自己画的那几个按同样的占格给它一张。
func MenuIcon(name string) *mygo.MenuIcon {
	if ic, ok := menuIcons.Load(name); ok {
		return ic.(*mygo.MenuIcon)
	}
	ic := mygo.NewMenuIconSymbol(name)
	if svg := own[name]; svg != nil {
		var err error
		if ic, err = mygo.NewMenuIconSVG(svg[sfsymbols.Regular], true); err != nil {
			panic(err) // 图是自己写死的，画不出来就是代码错了
		}
	}
	menuIcons.Store(name, ic)
	return ic
}
