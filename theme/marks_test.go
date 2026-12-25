package theme_test

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/liustack/mywhale/theme"
)

// 标记的颜色就是系统的语义色，浅色、深色、增强对比度各一个。数从 macOS 27.3 的 NSColor 和苹果的颜色表来。
func TestMarksAreTheSystemsColors(t *testing.T) {
	for _, c := range []struct {
		name string
		got  s.Color
		want [4]string
	}{
		{"systemOrange", theme.Waiting, [4]string{"#ff8d28", "#ff9230", "#c55300", "#ffa056"}},
		{"systemRed", theme.Bad, [4]string{"#ff383c", "#ff4245", "#e9152d", "#ff6165"}},
		{"systemGreen", theme.Good, [4]string{"#34c759", "#30d158", "#008932", "#4ad968"}},
		{"systemBlue", theme.Unseen, [4]string{"#0088ff", "#0091ff", "#1e6ef4", "#5cb8ff"}},
	} {
		usual, strong, ok := c.got.Contrast()
		if !ok {
			t.Errorf("%s 不跟着增强对比度变", c.name)
			continue
		}
		l, d, _ := usual.Pair()
		hl, hd, _ := strong.Pair()
		for i, got := range []s.Color{l, d, hl, hd} {
			if want := s.Hex(c.want[i]); got != want {
				t.Errorf("%s 第 %d 个是 %v，系统是 %v", c.name, i, got, want)
			}
		}
	}
}
