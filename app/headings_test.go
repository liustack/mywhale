package app_test

import (
	"cmp"
	"image"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// 标题只有这几种字样。一样的地方用一样的：左栏、右栏（连它推进去的页）、技能和连接器窗口左边的列表、⌘K，
// 分组标题都是 Section。表单和详情页里的分组、小窗口、卡片是 Headline。整页一个的是 PageTitle 和 Title。
var headingFaces = []struct {
	name  string
	style s.Attr
}{{"Section", theme.Section}, {"Headline", theme.Headline}, {"PageTitle", theme.PageTitle}, {"Title", theme.Title}}

// inked 是一块地方里的字：画了多高，一共用了多少墨。字大一号、粗一档、深一档，这两个数都对不上。
type inked struct{ high, sum float64 }

func inkIn(img *image.RGBA, r ui.Rect, scale float32) inked {
	at := image.Rect(int(r.X*scale), int(r.Y*scale), int((r.X+r.W)*scale), int((r.Y+r.H)*scale)).Intersect(img.Bounds())
	if at.Empty() {
		return inked{}
	}
	light := func(x, y int) float64 {
		c := img.RGBAAt(x, y)
		return float64(c.R) + float64(c.G) + float64(c.B)
	}
	paper := light(at.Max.X-1, at.Min.Y)
	top, bottom, sum := at.Max.Y, at.Min.Y, 0.0
	for y := at.Min.Y; y < at.Max.Y; y++ {
		for x := at.Min.X; x < at.Max.X; x++ {
			if d := paper - light(x, y); d > 24 {
				top, bottom, sum = min(top, y), max(bottom, y+1), sum+d/paper
			}
		}
	}
	return inked{float64(bottom - top), sum}
}

// faceOf 说一个标题是哪一种字样，都不是就是空的。
func faceOf(text string, got inked) string {
	for _, f := range headingFaces {
		want, ok := faces[f.name][text]
		if !ok {
			want = faceInk(text, f.style)
			if faces[f.name] == nil {
				faces[f.name] = map[string]inked{}
			}
			faces[f.name][text] = want
		}
		if math.Abs(got.high-want.high) <= 2 && math.Abs(got.sum-want.sum) <= 0.1*want.sum { // 贴着滚动淡出的那条会浅一点，常规和半粗差两成
			return f.name
		}
	}
	return ""
}

// faces 是已经画过的，按字样和字记。同一个标题在几十屏里都有，每次都要和几种字样比。
var faces = map[string]map[string]inked{}

// faceInk 把这句话照一种字样单独画一遍。
func faceInk(text string, style s.Attr) inked {
	tt := ui.NewTesterWith(func() {
		theme.Apply(ui.Current())
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Group), s.Padding(theme.SM), s.Align(s.Start)).Children(func() {
			ui.Text(text).Style(style, theme.OneLine).Role(ui.RoleHeading)
		})
	}, 900, 48, ui.TesterOptions{ReduceMotion: true, Now: noon})
	defer tt.Close()
	tt.SetLocale("zh-CN")
	tt.SetScale(2)
	a, _ := tt.AccessByRole(ui.RoleHeading, text)
	a.Bounds.W += 4
	return inkIn(tt.Image(), a.Bounds, 2)
}

// 分组标题在一列里只有一种样子，换一屏、推进去一页都不变。
func TestHeadingsLookTheSameEverywhere(t *testing.T) {
	columns, names := map[string]int{}, map[string]int{}
	for _, c := range screens(true) {
		tt := c.show(t, fake.New(func() time.Time { return noon }, 0))
		img := tt.Image()
		wide := float32(img.Bounds().Dx()) / 2
		for _, a := range tt.AccessAll() {
			if a.Role != ui.RoleHeading || a.Bounds.H == 0 || a.Bounds.H < a.UnclippedBounds.H {
				continue
			}
			if len([]rune(a.Name)) > 24 { // 长得要折行或者截断的是一件事的名字，不是分组标题
				continue
			}
			if a.Bounds.Y < theme.BarHeight && a.Bounds.H == theme.Capsule { // 工具栏上的胶囊：头像、名字和一句话，不是一种字样
				continue
			}
			column, want := "", []string{"Headline", "PageTitle", "Title"}
			switch {
			case c.side == 0 && strings.HasPrefix(c.name, "搜索面板") && a.Bounds.X > theme.SidebarWidth && a.Bounds.X < wide-theme.InspectorWidth:
				column, want = "⌘K", []string{"Section"}
			case c.side == 0 && a.Bounds.X < theme.SidebarWidth:
				column, want = "左栏", []string{"Section"}
			case c.side == 0 && a.Bounds.X >= wide-theme.InspectorWidth && a.Bounds.Y < theme.BarHeight && strings.HasPrefix(c.name, "右栏："):
				column, want = "右栏推进去那页的标题", []string{"PageTitle"}
			case c.side == 0 && a.Bounds.X >= wide-theme.InspectorWidth:
				column, want = "右栏", []string{"Section"}
			case c.side > 0 && a.Bounds.X < c.side/4: // 盖在上面的小窗口再靠左也不到这里
				column, want = "窗口左边的列表", []string{"Section"}
			}
			columns[column]++
			names[a.Name]++
			if got := faceOf(a.Name, inkIn(img, a.Bounds, 2)); !slices.Contains(want, got) {
				t.Errorf("%s，%s：「%s」是 %q（%v），应当是 %q", c.name, cmp.Or(column, "表单和卡片"), a.Name, got, inkIn(img, a.Bounds, 2), want)
			}
		}
	}
	for _, want := range []string{"⌘K", "右栏", "右栏推进去那页的标题", "窗口左边的列表", ""} {
		if columns[want] == 0 {
			t.Errorf("一个「%s」的标题都没量到", want)
		}
	}
	for _, group := range []string{"等你", "结束了"} { // 支线分的几组，组名也是标题
		if names[group] == 0 {
			t.Errorf("支线那组里的「%s」不是标题，或者没画出来", group)
		}
	}
}
