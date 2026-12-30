package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/gallery"
)

const accounts = `# 图书角三月小结

这个月一共借出 38 本，归还 35 本。

新买的书架花了 260 元，从活动经费里出。

- 借出 38 本
- 归还 35 本
`

// looking 是画廊里开着的一个文件，底下能跟东京之行说。
type looking struct {
	*viewing
	path string
}

func look(t *testing.T, o setup, name, text string) *looking {
	t.Helper()
	world, _ := owned(t)
	o.world, o.gallery, o.kinds, o.saved = world, true, gallery.System, app.Saved{Whale: fake.Tokyo}
	l := &looking{viewing: &viewing{desk: open(t, o)}, path: filepath.Join(t.TempDir(), name)}
	l.put(t, text)
	l.shows(t)
	return l
}

func (l *looking) put(t *testing.T, text string) {
	t.Helper()
	if err := os.WriteFile(l.path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (l *looking) shows(t *testing.T) {
	t.Helper()
	l.opens(t)
	l.waitFor(t, "文件画出来", func() bool {
		l.Advance(settle)
		return ui.Untrack(l.win.Gallery.Path) == l.path && l.HasText("图书角三月小结")
	})
}

// opens 把文件拖进对话，点一下看它。
func (l *looking) opens(t *testing.T) {
	t.Helper()
	l.DropFiles(ui.Point{X: 620, Y: 400}, l.path)
	l.Advance(settle)
	if err := l.Click("快速查看 " + filepath.Base(l.path)); err != nil {
		t.Fatal(err)
	}
}

// choose 三击选中第一处写着 text 的一段。
func (l *looking) choose(t *testing.T, text string) {
	t.Helper()
	for _, a := range l.AccessAll() {
		if a.Name == text && (a.Role == ui.RoleText || a.Role == ui.RoleHeading) {
			p := ui.Point{X: a.Bounds.X + a.Bounds.W/20, Y: a.Bounds.Y + 8}
			l.ClickAt(p)
			l.ClickCount(p, 3)
			l.Advance(settle)
			return
		}
	}
	t.Fatalf("没有写着 %q 的一段，写着的是 %q", text, l.Texts())
}

func (l *looking) says(t *testing.T) {
	t.Helper()
	if err := l.Click("说说这里"); err != nil {
		t.Fatalf("%v，写着的是 %q", err, l.Texts())
	}
	l.Advance(settle)
}

const (
	lent   = "这个月一共借出 38 本，归还 35 本。"
	bought = "新买的书架花了 260 元，从活动经费里出。"
)

// 选中一段，旁边出现「说说这里」，点了就引到输入框上面，能攒几处，每一处都能去掉。说完进那头鲸鱼的对话，
// 那一句话上面还看得见当时指着的是哪一段，点它回到文件的那一处。
func TestPointingAtAPassage(t *testing.T) {
	for name, dark := range map[string]bool{"light": false, "dark": true} {
		t.Run(name, func(t *testing.T) { pointAtAPassage(t, name, dark) })
	}
}

func pointAtAPassage(t *testing.T, name string, dark bool) {
	l := look(t, setup{dark: dark}, "小结.md", accounts)
	if l.command(t, "gallery-point") {
		t.Error("什么都没选，菜单里的「说说这里」没有置灰")
	}
	l.choose(t, lent)
	l.shoot(t, "text-chosen-"+name)
	l.says(t)
	if _, ok := l.AccessNamed("说说这里"); ok {
		t.Error("已经引到输入框上面了，按钮还在")
	}
	l.choose(t, bought)
	l.says(t)
	l.choose(t, "图书角三月小结")
	if !l.command(t, "gallery-point") {
		t.Error("选中了一段，菜单里的「说说这里」还是灰的")
	}
	l.Advance(settle)
	chips := func() (out []string) {
		for _, a := range l.AccessAll() {
			if a.Role == ui.RoleButton && strings.HasPrefix(a.Name, "第 ") && a.Bounds.W > 0 {
				out = append(out, a.Name)
			}
		}
		return out
	}
	if got := chips(); len(got) != 3 {
		t.Fatalf("输入框上面是 %q，应当有三处", got)
	}
	if a, ok := l.starts("移除 第 3 处"); !ok {
		t.Fatalf("第三处去不掉，按得着的有 %q", l.Texts())
	} else {
		l.ClickAt(center(a.Bounds))
	}
	l.Advance(settle)
	l.shoot(t, "text-chips-"+name)
	if got := chips(); len(got) != 2 || !strings.Contains(got[0], lent) || !strings.Contains(got[1], bought) {
		t.Fatalf("去掉一处以后剩 %q", got)
	}
	l.Type("这两个数对不上")
	l.press(0, ui.KeyEnter)
	said := l.sent(t)
	if said.Text != "这两个数对不上" || len(said.Points) != 2 || said.Points[0].Raw != lent || said.Points[1].Raw != bought {
		t.Fatalf("进了对话的是 %+v", said)
	}
	if got := chips(); len(got) != 0 {
		t.Errorf("说完了，输入框上面还剩 %q", got)
	}
	l.tidy(t)

	l.press(0, ui.KeyEscape)
	l.press(0, ui.KeyEscape)
	l.Advance(settle)
	if l.inGallery() {
		t.Fatal("画廊没关")
	}
	l.shoot(t, "text-said-"+name)
	a, ok := l.starts("第 2 处")
	if !ok {
		t.Fatalf("对话里没有指着的那一段，写着的是 %q", l.Texts())
	}
	l.ClickAt(center(a.Bounds))
	l.waitFor(t, "回到那一处", func() bool { l.Advance(settle); return l.inGallery() && l.HasText("图书角三月小结") })
	l.shoot(t, "text-back-"+name)
}

// 表格里点一格也一样，说的是哪一行哪一列。
func TestPointingAtACell(t *testing.T) {
	for name, dark := range map[string]bool{"light": false, "dark": true} {
		world, _ := owned(t)
		l := &looking{viewing: &viewing{desk: open(t, setup{dark: dark, world: world, gallery: true, kinds: gallery.System, saved: app.Saved{Whale: fake.Tokyo}})}, path: filepath.Join(t.TempDir(), "酒店.csv")}
		l.put(t, "酒店,地方,一晚\n竹屋,上野,860\n河边,浅草,740\n灯下,藏前,790\n")
		l.opens(t)
		l.waitFor(t, "表格画出来", func() bool { l.Advance(settle); return l.HasText("740") })
		if err := l.Click("740"); err != nil {
			t.Fatal(err)
		}
		l.Advance(settle)
		l.shoot(t, "table-chosen-"+name)
		l.says(t)
		l.Type("这个价不对，再查一次")
		l.shoot(t, "table-chip-"+name)
		l.press(0, ui.KeyEnter)
		if said := l.sent(t); len(said.Points) != 1 || said.Points[0].Raw != "740" || said.Points[0].Where != "第 2 行，一晚" {
			t.Errorf("进了对话的是 %+v", said)
		}
		l.tidy(t)
	}
}

// 指过的那一段在说之前改没了，话不发，写了一半的都还在，那一处底下说一句为什么。去掉它就能发。
func TestAPassageThatIsGoneIsNotSent(t *testing.T) {
	l := look(t, setup{}, "小结.md", accounts)
	was := l.world.Services().Conversations.Entries(fake.Tokyo, 0, 1000)
	l.choose(t, lent)
	l.says(t)
	l.put(t, strings.Replace(accounts, "归还 35 本。", "归还 38 本。", 1))
	l.Type("这个数不对")
	l.press(0, ui.KeyEnter)
	l.Advance(settle)
	if now := l.world.Services().Conversations.Entries(fake.Tokyo, 0, 1000); len(now) != len(was) {
		t.Fatalf("对话里多了 %+v", now[len(was):])
	}
	if !l.HasText("这个数不对") || !l.HasText("没发出去，这一段已经不在文件里了。") {
		t.Errorf("写着的是 %q", l.Texts())
	}
	l.shoot(t, "text-gone")
	a, ok := l.starts("移除 第 1 处")
	if !ok {
		t.Fatal("那一处去不掉")
	}
	l.ClickAt(center(a.Bounds))
	l.press(0, ui.KeyEnter)
	if said := l.sent(t); said.Text != "这个数不对" || said.Kind != chat.User || len(said.Points) != 0 {
		t.Errorf("发出去的是 %+v", said)
	}
}

// 网页指的是它的源码，画廊里和单独打开都一样。点输入框上面那一处，源码翻出来，选着那一段。
func TestPointingInTheSourceOfAPage(t *testing.T) {
	for name, inGallery := range map[string]bool{"单独一页": false, "画廊": true} {
		t.Run(name, func(t *testing.T) {
			v := atLantern(t, setup{gallery: inGallery}, nil)
			v.press1(t)
			v.waitFor(t, "网页跑起来", func() bool { return len(v.ran) == 1 })
			v.draws(t)
			if v.command(t, "gallery-point") {
				t.Error("网页自己的画面上，没有什么可指的")
			}
			v.press(ui.Cmd, ui.KeySlash)
			v.Advance(settle)
			v.ClickAt(ui.Point{X: 700, Y: 300})
			v.press(ui.Cmd, ui.KeyA)
			if err := v.Click("说说这里"); err != nil {
				t.Fatalf("%v，写着的是 %q", err, v.Texts())
			}
			v.Advance(settle)
			a, ok := v.starts("第 1 处")
			if !ok {
				t.Fatalf("输入框上面没有那一处，写着的是 %q", v.Texts())
			}
			v.press(0, ui.KeyEscape) // 键盘还给文件
			v.press(ui.Cmd, ui.KeySlash)
			if ui.Untrack(v.win.Pages.Source) || v.win.Gallery != nil && ui.Untrack(v.win.Gallery.Source) {
				t.Fatal("源码没有收起来")
			}
			v.ClickAt(center(a.Bounds))
			v.Advance(settle)
			if !ui.Untrack(v.win.Pages.Source) && !(v.win.Gallery != nil && ui.Untrack(v.win.Gallery.Source)) {
				t.Error("点了那一处，源码没有翻出来")
			}
			v.tidy(t)
		})
	}
}

// 图片上按「圈一处」再拖出一块，画面上留一圈，写着号码，和输入框上面那一块同一个号。发出去以后对话里是裁下来的那一块，
// 点它回到图上，那一块还圈着。
func TestPointingAtAPartOfAPicture(t *testing.T) {
	for _, dark := range []bool{false, true} {
		world, _ := owned(t)
		l := &looking{viewing: &viewing{desk: open(t, setup{dark: dark, world: world, gallery: true, kinds: gallery.System, saved: app.Saved{Whale: fake.Tokyo}})}, path: filepath.Join(t.TempDir(), "封面.jpg")}
		data, err := os.ReadFile("fake/testdata/lantern.jpg")
		if err != nil {
			t.Fatal(err)
		}
		l.put(t, string(data))
		l.opens(t)
		l.waitFor(t, "图片量好", func() bool { return ui.Untrack(l.win.Gallery.CanMark) })
		if !l.command(t, "gallery-mark") {
			t.Fatal("菜单里的「圈一处」是灰的")
		}
		l.Advance(settle)
		marked := func(n int) func() bool {
			return func() bool { _, ok := l.starts("第 " + string(rune('0'+n)) + " 处"); return ok }
		}
		l.Drag(ui.Point{X: 700, Y: 200}, ui.Point{X: 860, Y: 320})
		l.waitFor(t, "圈好", marked(1))
		l.ClickAt(ui.Point{X: 640, Y: 420})
		l.waitFor(t, "点好", marked(2))
		l.Advance(settle)
		name := map[bool]string{false: "light", true: "dark"}[dark]
		l.shoot(t, "picture-marked-"+name)
		l.press(0, ui.KeyEscape)
		l.write(t, askAbout, "这里再亮一点，那里不要字")
		l.press(0, ui.KeyEnter)
		said := l.sent(t)
		if len(said.Points) != 2 || said.Points[0].Patch == nil || said.Points[0].Patch.W == 0 || said.Points[1].Patch == nil || said.Points[1].Patch.W != 0 {
			t.Fatalf("进了对话的是 %+v", said)
		}
		l.tidy(t)
		l.press(0, ui.KeyEscape)
		for l.inGallery() {
			l.press(0, ui.KeyEscape)
		}
		l.Advance(settle)
		l.shoot(t, "picture-said-"+name)
		a, ok := l.starts("第 1 处")
		if !ok {
			t.Fatalf("对话里没有圈的那一块，写着的是 %q", l.Texts())
		}
		l.ClickAt(center(a.Bounds))
		l.waitFor(t, "回到图上", func() bool { return l.inGallery() && ui.Untrack(l.win.Gallery.CanMark) })
		l.Advance(settle)
		l.shoot(t, "picture-back-"+name)
		if l.blue() == 0 {
			t.Error("回到图上，那一块没有圈着")
		}
		for _, p := range said.Points {
			os.RemoveAll(filepath.Dir(p.Patch.Crop))
		}
	}
}

// blue 数画面里大图那一块有多少强调色的点。
func (l *looking) blue() (n int) {
	im := l.Image()
	for y := 120; y < 1400; y++ {
		for x := 640; x < im.Rect.Max.X; x++ {
			if c := im.RGBAAt(x, y); c.B > 200 && c.R < 90 && c.G > 80 && c.G < 150 {
				n++
			}
		}
	}
	return n
}
