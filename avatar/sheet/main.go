// sheet 把一批头像拼成一张 SVG 总览图，改画法时用眼睛检查。
//
//	go run ./avatar/sheet | rsvg-convert -z 1.5 | magick - -quality 92 docs/assets/avatars.webp
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/liustack/mywhale/avatar"
)

var names = strings.Fields(`小蓝 Moby 阿诺 Luna 海棠 Atlas 团子 Nova 老白 Echo 芝麻 Juno 北冥 Pixel 豆包 Orion
	星野 Willow 阿鲲 Hugo 木木 Iris 小满 Felix 青柠 Ruby 大福 Oscar 雪球 Milo 浪花 Ada
	汤圆 Leo 橘子 Zoe 麦冬 Finn 可乐 Ivy 山竹 Max 月半 Cleo 鱼丸 Theo 布丁 Nina
	🐳 Kai 芋头 Mia 石头 Sam 云朵 Eva 花生 Rex 秋秋 Gus 年糕 Lily 咕噜 Otto`)

type sheet struct{ strings.Builder }

func (s *sheet) put(x, y, size float64, name string, o avatar.Options) {
	a, err := avatar.New(name, o)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	a.Size = 0 // 宽高由这里定
	fmt.Fprint(s, strings.Replace(a.SVG(avatar.SVGOptions{}), "<svg ",
		fmt.Sprintf(`<svg x="%g" y="%g" width="%g" height="%g" `, x, y, size, size), 1))
}

func (s *sheet) rect(x, y, w, h float64, fill string) {
	fmt.Fprintf(s, `<rect x="%g" y="%g" width="%g" height="%g" fill="%s"/>`, x, y, w, h, fill)
}

func main() {
	var s sheet
	const w, h, half = 1440, 1300, 720
	fmt.Fprintf(&s, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d">`, w, h, w, h)
	s.rect(0, 0, half, h, "#ffffff")
	s.rect(half, 0, half, h, "#1e1e1e")
	for side := range 2 {
		left := float64(side)*half + 32
		// 64 个名字，左右各 32 个
		for i, n := range names[side*32 : side*32+32] {
			s.put(left+float64(i%8)*83, 32+float64(i/8)*83, 73, n, avatar.Options{})
		}
		// 真实的侧边栏大小
		for i, n := range names[:36] {
			s.put(left+float64(i%18)*36.6, 372+float64(i/18)*40, 32, n, avatar.Options{Size: 32})
			s.put(left+float64(i)*18.25, 454, 16, n, avatar.Options{Size: 16})
		}
		// 六种状态各一排，每排有大有小
		for j, st := range avatar.AllStates() {
			y := 494 + float64(j)*130
			for i, n := range names[side*4 : side*4+4] {
				s.put(left+float64(i)*130, y, 118, n, avatar.Options{State: st})
			}
			for i, n := range names[side*4 : side*4+9] {
				if i < 6 {
					s.put(left+526+float64(i%3)*44, y+float64(i/3)*42, 36, n, avatar.Options{State: st, Size: 36, Frame: avatar.FrameCircle})
				}
				if i < 5 {
					s.put(left+526+float64(i)*27, y+90, 18, n, avatar.Options{State: st, Size: 18})
				}
			}
		}
	}
	s.WriteString("</svg>")
	fmt.Print(s.String())
}
