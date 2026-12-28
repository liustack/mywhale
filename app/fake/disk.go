package fake

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/liustack/mywhale/app/files"
)

// 假数据里说到的文件，盘上真的有一份：图、PDF、表格、文稿。点开看得到东西，拖得走，删掉了也真的没有。

// 几个文件夹。每头鲸鱼自己干活的在 dirOf。
const (
	papers  = "文稿"
	project = "项目/航海图"
	site    = "项目/官网"
	moved   = "挪走了" // 从来没有这个文件夹，放在里面的就是后来不在了的
)

// shared 是不挑地方的时候大家共用的那一处，在系统的临时文件夹里。
func shared() string { return filepath.Join(os.TempDir(), "mywhale-demo") }

// furnish 把全部文件写进 dir。已经有而且一样的不动，几个进程一起来也不会写坏。
func furnish(dir string) {
	for name, data := range contents() {
		if err := put(filepath.Join(dir, name), data); err != nil {
			log.Println("fake: a file of the demo is not there:", err) // 少一个文件，界面照样能看，它会显示成不在了
		}
	}
}

func put(path string, data []byte) error {
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() { // a link stood here once
		if was, err := os.ReadFile(path); err == nil && bytes.Equal(was, data) {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if end := f.Close(); err == nil {
		err = end
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// at 是一个假文件的完整路径。
func (w *World) at(name string) string { return filepath.Join(w.dir, name) }

// size 是它有多大，不在了的是 0。
func (w *World) size(name string) int64 {
	info, err := os.Stat(w.at(name))
	if err != nil {
		return 0
	}
	return info.Size()
}

// made 是它最近一次改是什么时候，不在了的是零值。
func (w *World) made(name string) time.Time {
	info, err := os.Stat(w.at(name))
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// shape is how large what is in it is, as the engine finds out when a file is
// handed over.
func (w *World) shape(name string) files.Shape {
	if name == papers+"/断网重发.mp4" {
		return files.Shape{W: 640, H: 400}
	}
	return files.Measure(w.at(name))
}

// clip is two seconds of a line being drawn, made with ffmpeg from the picture
// below: two seconds is all a frame needs.
//
//go:embed testdata/clip.mp4
var clip []byte

// lanternPage is a page of WebGL written by hand, lanternPicture what the app saw of
// it: PAGE_LOOK in package page/view makes it.
//
//go:embed testdata/lantern.html
var lanternPage []byte

//go:embed testdata/lantern.jpg
var lanternPicture []byte

const lantern = "浅草的灯笼.html"

// contents 是全部文件的内容，按从根上算起的名字。
var contents = sync.OnceValue(func() map[string][]byte {
	out := map[string][]byte{}
	text := func(name, body string) { out[name] = []byte(body) }
	text(project+"/README.md", readmeBefore)
	text(project+"/site.toml", siteBefore)
	text(site+"/news/1.4.md", newsBefore)
	text(site+"/news/en/1.4.md", newsEnBefore)
	text(site+"/news/旧版公告.md", oldNews)

	text(papers+"/README.en.md", readmeEn)
	text(papers+"/催问邮件.md", "# 关于限流\n\n你好：\n\n上周问过接口的限流规则，还没有收到书面答复。我们自己测了一遍，每分钟 60 次之后开始返回 429，平均 38 秒恢复。\n\n麻烦这周三之前确认两件事：\n\n1. 每分钟 60 次是不是正式的上限。\n2. 超出以后，返回里会不会带要等多久。\n\n谢谢。\n")
	text(papers+"/会议记录-1215.md", "# 12 月 15 日\n\n## 定了的\n\n- 预算上限 ¥12,000，超出要重新批\n- 接口冻结在周三，之后只修 bug\n\n## 没定的\n\n- 第三方 API 的限流，等对方书面答复\n")
	text(papers+"/接口说明-精简版.md", "# 接口说明\n\n## 取一页\n\n`GET /v1/pages?after=<号>`\n\n一次最多 100 条，旧的在前。没有更多时返回空的一页。\n\n## 限流\n\n每分钟 60 次。超出返回 `429`，等一会儿再试。\n")
	text(papers+"/发布说明-1.4.md", "# 1.4\n\n## 会丢数据的，先看这两条\n\n- 断网时发出的话，重连以后可能丢掉最后一句\n- 导出到一半退出，旧的那份会被清空\n\n## 别的修复\n\n- 深色下代码块的字看不清\n- 长对话往上翻时会跳一下\n- 拖进来的图片顺序不对\n- 名字很长的文件把按钮挤出去\n- 时区换了以后，日期差一天\n")
	text(papers+"/五天行程.md", "# 东京五天\n\n| 哪天 | 上午 | 下午 |\n| --- | --- | --- |\n| 3 月 26 日 | 到成田 | 上野公园 |\n| 3 月 27 日 | 浅草寺 | 隅田川边走走 |\n| 3 月 28 日 | 国立博物馆 | 谷中银座 |\n| 3 月 29 日 | 下北泽 | 井之头公园 |\n| 3 月 30 日 | 收拾 | 回家 |\n\n晚上都空着。\n")
	text(papers+"/错句本.md", "# 错句本\n\n## 讲过去的事\n\n| 说成了 | 该说 |\n| --- | --- |\n| Last year I go to Kyoto | Last year I went to Kyoto |\n| We eat many ramen | We ate a lot of ramen |\n\n## 多了一个字\n\n| 说成了 | 该说 |\n| --- | --- |\n| walk to everywhere | walk everywhere |\n")
	text(papers+"/原句和改法.md", "# 原句和改法\n\n1. Last year I go to Kyoto with a friend.\n   Last year I went to Kyoto with a friend.\n2. We eat many ramen.\n   We ate a lot of ramen.\n")

	text(papers+"/限流实测.csv", sheet("时间,第几次,返回,等了几秒", 600, func(i int) string {
		code, wait := 200, 0
		if i%90 >= 60 {
			code, wait = 429, 38
		}
		return fmt.Sprintf("10:%02d:%02d,%d,%d,%d", i/60%60, i%60, i+1, code, wait)
	}))
	text(papers+"/"+budget, sheet("项目,预算 Budget,实际 Actual,差 Diff", 24, func(i int) string {
		plan, spent := 300+i*40, 280+i*43
		return fmt.Sprintf("第 %d 项,%d,%d,%d", i+1, plan, spent, spent-plan)
	}))
	text(papers+"/生词表.csv", "词,意思,例句\nleftover,剩下的,We had some leftover ramen.\nshortcut,近路,I know a shortcut to the station.\ncrowded,挤,The train was crowded.\n")
	text(papers+"/对账/12 月流水.csv", sheet("日期,金额,对方", 214, func(i int) string { return fmt.Sprintf("2026-12-%02d,%d.00,第 %d 家", i%24+1, 40+i*7%900, i%31+1) }))
	text(papers+"/对账/对不上的.csv", "日期,金额,对账单,流水,像是什么\n2026-12-03,2.00,有,没有,手续费\n2026-12-09,318.00,有,没有,退款\n2026-12-17,2.00,有,没有,手续费\n")

	out[papers+"/测试报告.pdf"] = pdf("Scroll test report", "1000 messages, 6 minutes, macOS 26 and 27", "", "p50   1.4 ms", "p95   4.4 ms", "max   6.4 ms", "", "Cold start 1.36 s before, 0.23 s now.")
	out[papers+"/对账/12 月对账单.pdf"] = pdf("Statement, December 2026", "", "2026-12-03   fee          2.00", "2026-12-09   refund     318.00", "2026-12-17   fee          2.00")
	out[papers+"/上一版.png"] = picture()
	out[papers+"/对比图-浅色.png"] = bars(false)
	out[papers+"/对比图-深色.png"] = bars(true)
	out[papers+"/断网重发.mp4"] = clip
	out[papers+"/"+lantern] = lanternPage
	return out
})

const budget = "预算对照表 Budget vs Actual 2026 Q4 最终版 v3（含税）.csv"

const readmeEn = `# Sea Chart

## What it does

- Scrolls a chat of a thousand messages in under 7 ms a frame
- Takes files and pictures dragged into the message field

## Systems

- Tested on macOS 26 and 27
- Older versions are untested and may not install
`

func sheet(head string, rows int, row func(i int) string) string {
	var b strings.Builder
	b.WriteString(head + "\n")
	for i := range rows {
		b.WriteString(row(i) + "\n")
	}
	return b.String()
}

// pdf 写一页 PDF，头一行是标题。用系统自带的字体，只写得了英文。
func pdf(title string, lines ...string) []byte { return pdfOf([]sheetOf{{title, lines}}) }

// sheetOf 是 PDF 里的一页。
type sheetOf struct {
	title string
	lines []string
}

// pdfOf 写一份有好几页的 PDF。
func pdfOf(sheets []sheetOf) []byte {
	const before = 4 // 目录、页的清单、两种字体，后面每页两样：页和它的内容
	var kids strings.Builder
	var leaves []string
	for n, sh := range sheets {
		var page strings.Builder
		fmt.Fprintf(&page, "BT /F1 22 Tf 72 740 Td (%s) Tj ET\n", sh.title)
		for i, l := range sh.lines {
			fmt.Fprintf(&page, "BT /F2 12 Tf 72 %d Td (%s) Tj ET\n", 700-i*20, l)
		}
		at := before + 1 + n*2
		fmt.Fprintf(&kids, "%d 0 R ", at)
		leaves = append(leaves,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>", at+1),
			fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", page.Len(), page.String()))
	}
	objects := append([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids.String(), len(sheets)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Courier >>",
	}, leaves...)
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	starts := make([]int, len(objects))
	for i, o := range objects {
		starts[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	table := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, at := range starts {
		fmt.Fprintf(&b, "%010d 00000 n \n", at)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, table)
	return b.Bytes()
}

// canvas 是一张要画的图，fill 涂一块。
type canvas struct{ *image.NRGBA }

func newCanvas(wd, ht int, paper color.NRGBA) canvas {
	c := canvas{image.NewNRGBA(image.Rect(0, 0, wd, ht))}
	c.fill(0, 0, wd, ht, paper)
	return c
}

func (c canvas) fill(x0, y0, x1, y1 int, ink color.NRGBA) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c.SetNRGBA(x, y, ink)
		}
	}
}

func (c canvas) png() []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, c); err != nil {
		panic(fmt.Sprintf("fake: encode picture: %v", err))
	}
	return b.Bytes()
}

// picture 画一张像样的示意图当图片附件：一块深色面板上的几行字和一条曲线。
var picture = sync.OnceValue(func() []byte {
	const wd, ht = 640, 400
	c := newCanvas(wd, ht, color.NRGBA{0xF3, 0xF5, 0xF7, 255})
	c.fill(0, 0, wd, 44, color.NRGBA{0x1E, 0x33, 0x47, 255})
	c.fill(24, 16, 180, 28, color.NRGBA{0xD5, 0xDF, 0xE8, 255})
	for i, l := range []int{420, 360, 480, 300} {
		c.fill(24, 76+i*28, 24+l, 86+i*28, color.NRGBA{0xC4, 0xCD, 0xD6, 255})
	}
	for x := 24; x < wd-24; x++ {
		y := 300 + int(38*math.Sin(float64(x)/70)) - x/12
		c.fill(x, y, x+3, y+4, color.NRGBA{0x2C, 0x6E, 0x91, 255})
		c.fill(x, y+4, x+1, ht-24, color.NRGBA{0xE1, 0xEA, 0xF0, 255})
	}
	return c.png()
})

// bars 画一张前后对比的柱图。
func bars(dark bool) []byte {
	const wd, ht = 960, 600
	paper, line := color.NRGBA{0xFF, 0xFF, 0xFF, 255}, color.NRGBA{0xD8, 0xDD, 0xE2, 255}
	if dark {
		paper, line = color.NRGBA{0x1E, 0x1E, 0x1E, 255}, color.NRGBA{0x3A, 0x3A, 0x3A, 255}
	}
	c := newCanvas(wd, ht, paper)
	for y := 100; y <= 500; y += 100 {
		c.fill(80, y, wd-80, y+1, line)
	}
	for i, pair := range [][2]int{{380, 90}, {300, 140}, {340, 60}, {220, 120}} {
		x := 130 + i*190
		c.fill(x, 500-pair[0], x+56, 500, color.NRGBA{0x9A, 0xA7, 0xB4, 255})
		c.fill(x+66, 500-pair[1], x+122, 500, color.NRGBA{0x2C, 0x6E, 0x91, 255})
	}
	return c.png()
}
