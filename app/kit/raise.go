package kit

import (
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
)

// Raises 是一道上限能放宽到的几档，连已经花掉的一起算，都是好念的整数，各是多一半、一倍、两倍、四倍。
// 一条支线的上限和今天的上限都照这一套。
func Raises(limit, spent int64) []int64 {
	base := max(limit, spent)
	unit := int64(10_000)
	for unit*100 < base {
		unit *= 10
	}
	var out []int64
	for _, by := range []int64{15, 20, 30, 50} {
		out = append(out, (base*by/10+unit-1)/unit*unit)
	}
	return out
}

// times 是 Raises 的几档怎么说。
var times = [...]func(tokens string) string{locales.TaskRaiseHalf, locales.TaskRaiseDouble, locales.TaskRaiseTriple, locales.TaskRaiseFive}

// RaiseItems 把 Raises 的几档放进菜单，挑了哪一档就拿它叫 pick。花得很少的时候几档凑成同一个整数，只列一次。
func RaiseItems(m *ui.Menu, limit, spent int64, pick func(to int64)) {
	var last int64
	for i, to := range Raises(limit, spent) {
		if to == last {
			continue
		}
		last = to
		m.Item(times[i](Tokens(to))).OnClick(func() { pick(to) })
	}
}
