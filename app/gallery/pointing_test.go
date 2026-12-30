package gallery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// desk is a page of ours on its own, and what was pointed at on it.
type desk struct {
	*ui.Tester
	t    *testing.T
	page Page
	got  []kit.Pointed
	c    *ui.Context
}

// act runs fn as a handler of the window's.
func (d *desk) act(fn func()) {
	d.c.Post(fn)
	d.Frame()
}

func lay(t *testing.T, name, text string, read func(string) (Page, error)) *desk {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	page, err := read(path)
	if err != nil {
		t.Fatal(err)
	}
	d := &desk{t: t, page: page}
	d.Tester = ui.NewTester(func() {
		d.c = ui.Current()
		theme.Apply(d.c)
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Leaf)).Children(func() {
			page.View(Here{Back: func() {}, CanPoint: func() bool { return true }, Point: func(p kit.Pointed) { d.got = append(d.got, p) }})
		})
	}, 760, 900)
	t.Cleanup(d.Close)
	d.SetLocale("zh-CN")
	d.rest()
	return d
}

func (d *desk) rest() {
	for range 20 {
		d.Advance(50 * time.Millisecond)
		d.Frame()
	}
}

// at is a point in the nth element that reads text, x of its width along.
func (d *desk) at(text string, n int, x float32) ui.Point {
	d.t.Helper()
	for _, a := range d.AccessAll() {
		if a.Name != text || a.Role != ui.RoleText && a.Role != ui.RoleHeading {
			continue
		}
		if n--; n < 0 {
			return ui.Point{X: a.Bounds.X + a.Bounds.W*x, Y: a.Bounds.Y + min(a.Bounds.H/2, 8)}
		}
	}
	d.t.Fatalf("nothing reads %q", text)
	return ui.Point{}
}

// points presses the button and gives what came of it.
func (d *desk) points() kit.Pointed {
	d.t.Helper()
	d.rest()
	d.got = nil
	if err := d.Click("说说这里"); err != nil {
		d.t.Fatalf("no button: %v, it shows %q", err, d.Texts())
	}
	d.rest()
	if len(d.got) != 1 {
		d.t.Fatalf("pointed at %+v, it shows %q", d.got, d.Texts())
	}
	p := d.got[0]
	if p.Text[p.At:p.At+len(p.Raw)] != p.Raw {
		d.t.Fatalf("%q does not stand at %d", p.Raw, p.At)
	}
	return p
}

const story = `# 图书角 **三月**小结

- 借出 38 本
- 归还 38 本

这里有 *斜的* 和 ` + "`代码`" + ` 和 [一个链接](https://example.com)，还有 &amp; 号。
第二行接着写。

> 归还 38 本

| 项目 | 金额 | 退回 |
| --- | --- | --- |
| 书架 | 38 | 12 |
| 纸箱 | 38 | 38 |
| 灯 | 5 | 0 |

` + "```\n收 38\n付 38\n```\n"

// all points at the nth text that reads so, all of it.
func (d *desk) all(text string, n int) kit.Pointed {
	d.t.Helper()
	at := d.at(text, n, 0.05)
	d.ClickAt(at) // a third click counts as one only where the first was
	d.ClickCount(at, 3)
	return d.points()
}

func TestADocumentIsPointedAtWhereItIsWritten(t *testing.T) {
	d := lay(t, "小结.md", story, readMarkdown)
	nth := func(what string, n int) int {
		at := -1
		for range n + 1 {
			at += 1 + strings.Index(story[at+1:], what)
		}
		return at
	}
	for _, c := range []struct {
		text string
		n    int
		raw  string
		at   int
	}{
		{"借出 38 本", 0, "借出 38 本", nth("借出 38 本", 0)},
		{"归还 38 本", 0, "归还 38 本", nth("归还 38 本", 0)},
		{"归还 38 本", 1, "归还 38 本", nth("归还 38 本", 1)},
		{"38", 0, "38", nth("| 38 |", 0) + 2},
		{"38", 1, "38", nth("| 38 |", 1) + 2},
		{"38", 2, "38", nth("| 38 |", 1) + 7},
	} {
		if p := d.all(c.text, c.n); p.Raw != c.raw || p.At != c.at {
			t.Errorf("%s %d: %q at %d, want %d", c.text, c.n, p.Raw, p.At, c.at)
		}
	}
	// Across what is written otherwise than it shows, and across paragraphs.
	d.Drag(d.at("这里有 斜的 和 代码 和 一个链接，还有 & 号。 第二行接着写。", 0, 0), d.at("归还 38 本", 1, 0.99))
	p := d.points()
	if want := story[strings.Index(story, "这里有"):strings.Index(story, "\n\n| 项目")]; p.Raw != want || !strings.HasPrefix(p.Shown, "这里有 斜的 和 代码 和 一个链接，还有 & 号。 第二行接着写。\n归还") {
		t.Errorf("%q reads %q", p.Raw, p.Shown)
	}
	d.Drag(d.at("书架", 0, 0), d.at("12", 0, 0.99))
	if p := d.points(); p.Raw != "书架 | 38 | 12" {
		t.Errorf("a row is %q", p.Raw)
	}
	if p := d.all("收 38\n付 38", 0); !strings.HasPrefix(p.Raw, "收 38") {
		t.Errorf("code is %q", p.Raw)
	}
}

// Where the same words stand in two places nobody can tell apart, it says so and
// points at neither.
func TestWhatCannotBeToldApartIsNotGuessed(t *testing.T) {
	d := lay(t, "图.md", "![灯](a.png) 灯\n\n别的 ![灯](b.png) 灯\n", readMarkdown)
	var in []string
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleText && strings.Contains(a.Name, "灯") {
			in = append(in, a.Name)
		}
	}
	at := d.at(in[0], 0, 0)
	d.Drag(at, ui.Point{X: at.X + 9, Y: at.Y})
	d.rest()
	if err := d.Click("说说这里"); err != nil {
		t.Fatal(err)
	}
	d.rest()
	if len(d.got) != 0 || !d.HasText("这几个字不止一处，多选一点。") {
		t.Errorf("pointed at %+v, it shows %q", d.got, d.Texts())
	}
}

func TestLinesOfATextArePointedAt(t *testing.T) {
	for _, text := range []string{"第一行\n第二行 38\n第三行\n", "第一行\r\n第二行 38\r\n第三行\r\n"} {
		d := lay(t, "话.txt", text, ReadText)
		st := d.page.(*textPage).st
		if d.HasText("说说这里") {
			t.Error("the button is there with nothing selected")
		}
		at := strings.Index("第一行\n第二行 38\n第三行\n", "38")
		st.Select(at, at+len("38\n第三"))
		p := d.points()
		if want := text[strings.Index(text, "38") : strings.Index(text, "三行")+len("三")]; p.Raw != want || p.Where != "第 2 到 3 行" {
			t.Errorf("%q at %d, %s, want %q", p.Raw, p.At, p.Where, want)
		}
		if d.HasText("说说这里") {
			t.Error("the button is still there once it is above the field")
		}
	}
}

const sheet = "项目,金额,备注\n书架,38,\n\n\"纸箱, 大\",38,\"说\"\"好\"\"了\"\n灯,5,\"两\n行\"\n"

func TestCellsArePointedAt(t *testing.T) {
	d := lay(t, "账.csv", sheet, readTable)
	choose := func(cols string, rows ...int) kit.Pointed {
		t.Helper()
		page := d.page.(*tablePage)
		page.chosen.Replace(rows...)
		if cols != "" {
			page.columns = func() []string { return strings.Split(cols, " ") }
		}
		page.pick.Again()
		d.rest()
		return d.points()
	}
	d.ClickAt(d.at("38", 1, 0.5))
	if p := d.points(); p.Raw != "38" || p.At != strings.LastIndex(sheet, "38") || p.Where != "第 2 行，金额" || len(p.Columns) != 0 {
		t.Errorf("a click on a cell points at %q at %d, %s", p.Raw, p.At, p.Where)
	}
	for _, c := range []struct {
		cols string
		rows []int
		raw  string
		cut  []string
	}{
		{"0", []int{1}, `"纸箱, 大"`, nil},
		{"0 1", []int{1}, `"纸箱, 大",38`, nil},
		{"2", []int{1}, `"说""好""了"`, nil},
		{"2", []int{2}, "\"两\n行\"", nil},
		{"2", []int{0}, "书架,38,", []string{"备注"}},
		{"1", []int{1, 2}, sheet[strings.Index(sheet, "\"纸箱") : len(sheet)-1], []string{"金额"}},
		{"0 1 2", []int{0}, "书架,38,", nil},
	} {
		if p := choose(c.cols, c.rows...); p.Raw != c.raw || strings.Join(p.Columns, " ") != strings.Join(c.cut, " ") {
			t.Errorf("%s of %v: %q, columns %q, want %q, %q", c.cols, c.rows, p.Raw, p.Columns, c.raw, c.cut)
		}
	}
}

// Asked to see a place again, a page has it in sight and marks it, that one and no
// other that reads the same. What is no longer there is not marked.
func TestAPageGoesBackToAPlace(t *testing.T) {
	long := strings.Repeat("前面的一段，说一件小事。\n\n", 80) + story + strings.Repeat("\n后面的一段。\n", 80)
	reach := func(d *desk, p kit.Pointed) {
		t.Helper()
		d.act(func() { d.page.(Reached).Reach(p) })
		d.rest()
	}
	d := lay(t, "小结.md", long, readMarkdown)
	page := d.page.(*markdownPage)
	at := strings.Index(long, "| 38 | 38 |") + 7
	reach(d, kit.Pointed{Raw: "38", At: at})
	if n := ui.Untrack(func() int { return page.lit.Get().at }); page.lit.Peek().words != "38" || n != 5 {
		t.Errorf("marked %q, number %d of %d", page.lit.Peek().words, n, page.lit.Peek().of)
	}
	if got := d.at("38", 2, 0.5); got.Y < 0 || got.Y > 900 {
		t.Errorf("it is at %v, out of sight", got)
	}
	if d.yellow() == 0 {
		t.Error("nothing is marked")
	}
	reach(d, kit.Pointed{Raw: "一段早就改掉的话", At: at})
	if d.yellow() != 0 {
		t.Error("what is gone is marked")
	}

	d = lay(t, "话.txt", strings.Repeat("一行\r\n", 200)+"要看的一行\r\n"+strings.Repeat("一行\r\n", 200), ReadText)
	text := d.page.(*textPage)
	reach(d, kit.Pointed{Raw: "要看的一行", At: 0}) // it moved, and stands once
	if got := text.st.SelectedText(); got != "要看的一行" {
		t.Errorf("chosen is %q", got)
	}
	if a, z := text.st.VisibleLines(); a > 200 || z < 200 {
		t.Errorf("lines %d to %d show", a, z)
	}
	if _, ok := d.AccessNamed("说说这里"); ok {
		t.Error("what one came to see is offered as something new")
	}

	rows := "月份,金额\n" + strings.Repeat("一月,3\n", 300) + "三月,38\n" + strings.Repeat("四月,4\n", 300)
	d = lay(t, "账.csv", rows, readTable)
	reach(d, kit.Pointed{Raw: "38", At: strings.Index(rows, "38")})
	grid := d.page.(*tablePage)
	if keys := grid.chosen.PeekKeys(); len(keys) != 1 || keys[0] != 300 {
		t.Errorf("rows %v are chosen", keys)
	}
	if got := ui.Untrack(grid.columns); len(got) != 1 || got[0] != "1" {
		t.Errorf("columns %v are chosen", got)
	}
	d.at("38", 0, 0.5)
}

// yellow counts the pixels of a found word.
func (d *desk) yellow() (n int) {
	im := d.Image()
	for y := im.Rect.Min.Y; y < im.Rect.Max.Y; y++ {
		for x := im.Rect.Min.X; x < im.Rect.Max.X; x++ {
			if c := im.RGBAAt(x, y); c.R > 240 && c.G > 220 && c.B < 180 {
				n++
			}
		}
	}
	return n
}
