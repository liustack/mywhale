// sheet 把一批头像拼成一张 SVG 总览图，改画法时用眼睛检查。
//
//	go run ./avatar/sheet | rsvg-convert | magick - -quality 90 docs/assets/avatars.webp
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/liustack/mywhale/avatar"
)

var names = strings.Fields(`小鲸 写手 资料员 账房 译员 守夜人 Coach Moby 阿诺 Luna 海棠 Atlas
	团子 Nova 老白 Echo 芝麻 Juno 北冥 Pixel 豆包 Orion 青柠 Ada`)

type sheet struct{ strings.Builder }

func (s *sheet) put(x, y, size float64, name string, o avatar.Options) {
	p, err := avatar.New(name, o)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	p.Size = 0 // 宽高由这里定
	fmt.Fprint(s, strings.Replace(p.SVG(avatar.SVGOptions{}), "<svg ",
		fmt.Sprintf(`<svg x="%g" y="%g" width="%g" height="%g" `, x, y, size, size), 1))
}

func main() {
	var s sheet
	const half, h = 760, 1130
	fmt.Fprintf(&s, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d">`, 2*half, h, 2*half, h)
	for side, bg := range []string{"#ffffff", "#0f2a3a"} {
		left := float64(side) * half
		fmt.Fprintf(&s, `<rect x="%g" width="%d" height="%d" fill="%s"/>`, left, half, h, bg)
		left += 32
		for i, n := range names { // 大图，然后是二倍屏上 40 点和 20 点的画法
			s.put(left+float64(i%6)*117, 32+float64(i/6)*117, 104, n, avatar.Options{})
			s.put(left+float64(i%12)*58, 510+float64(i/12)*54, 40, n, avatar.Options{Size: 80})
			s.put(left+float64(i)*29, 626, 20, n, avatar.Options{Size: 40})
		}
		// 六种状态各一列，每行一种身形
		for i, f := range avatar.AllForms() {
			for j, st := range avatar.AllStates() {
				s.put(left+float64(j)*117, 672+float64(i)*87, 78, names[i+side*6], avatar.Options{Form: f, State: st})
			}
		}
	}
	s.WriteString("</svg>")
	fmt.Print(s.String())
}
