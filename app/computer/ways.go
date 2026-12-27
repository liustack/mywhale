package computer

import (
	"strconv"
	"strings"

	"github.com/liustack/mywhale/locales"
)

// Helper 是系统设置的列表里那个程序的名字。
const Helper = "MyWhale Computer Use"

// way 是在一种 macOS 上怎么允许。系统每改一次那一页，这里多一行，别处不写。
type way struct {
	since   [2]int // 从哪一版起
	control func(app string) string
	screen  func(app string) string
	// before 是点「去允许」之前要说清的一句，没有就是 nil。
	before func() string
}

// 27.3 把「辅助功能」改成了「系统与App保护覆盖」：先点加号，再挑给几个应用还是给全部。
var ways = []way{
	{since: [2]int{27, 3}, control: locales.ComputerGuideOverride, screen: locales.ComputerGuideSwitch, before: locales.ComputerRed},
	{control: locales.ComputerGuideSwitch, screen: locales.ComputerGuideSwitch},
}

// wayOn 挑这个版本的 macOS 用哪一种。
func wayOn(system string) way {
	major, rest, _ := strings.Cut(system, ".")
	minor, _, _ := strings.Cut(rest, ".")
	a, _ := strconv.Atoi(major)
	b, _ := strconv.Atoi(minor)
	for _, w := range ways {
		if a > w.since[0] || a == w.since[0] && b >= w.since[1] {
			return w
		}
	}
	return ways[len(ways)-1]
}

// How 是卡片上写的：在这台电脑上，这一样点哪几下。
func How(system string, p Permission) string {
	w := wayOn(system)
	if p == Screen {
		return w.screen(Helper)
	}
	return w.control(Helper)
}

// Before 是点「去允许」之前要让你知道的一句，没有就是空的。
func Before(system string) string {
	if w := wayOn(system); w.before != nil {
		return w.before()
	}
	return ""
}
