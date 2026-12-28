// Package kittest 是测试用的：数一屏里此刻画着哪些带颜色的标记。
package kittest

import (
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
)

// Flags 把一屏从头画一遍，返回画出来的每一处带颜色的标记。
func Flags(tt *ui.Tester) []kit.Flag {
	tt.Frame() // 还没画的先画完，免得同一处报两遍
	var out []kit.Flag
	stop := kit.Flags(func(f kit.Flag) { out = append(out, f) })
	defer stop()
	tt.SetScale(2) // 这里的窗口都是两倍的。倍率没变，画面也从头画，但不用把每个字重新描一遍
	return out
}
