// Package kittest 是测试用的：数一屏里此刻画着哪些带颜色的标记。
package kittest

import (
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
)

// Flags 把一屏从头画一遍，返回画出来的每一处带颜色的标记。
func Flags(tt *ui.Tester) []kit.Flag {
	tt.SetScale(1)
	tt.Frame()
	var out []kit.Flag
	stop := kit.Flags(func(f kit.Flag) { out = append(out, f) })
	defer stop()
	tt.SetScale(2) // 换了倍率，每一层都得重画
	tt.Frame()
	return out
}
