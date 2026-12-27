package app_test

import (
	"image"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/gallery"
)

// blankKind 让画廊里每个文件都是一张白图，不碰系统的视图。
func blankKind(string) gallery.Kind {
	return gallery.Kind{Name: "blank", Measure: func(string) (gallery.Measure, error) {
		return gallery.Measure{W: 300, H: 200, Pixels: 300}, nil
	}, Still: func(string, int) (image.Image, error) {
		return image.NewRGBA(image.Rect(0, 0, 300, 200)), nil
	}}
}

func (d *desk) inGallery() bool { return ui.Untrack(d.win.Gallery.Showing) }

// 画廊开着是一层模态：批准、拒绝的快捷键不起作用，菜单里也是灰的。会换掉底下对话的命令先关画廊再做。
func TestTheGalleryIsModal(t *testing.T) {
	world, _ := owned(t)
	d := open(t, setup{world: world, gallery: true, saved: app.Saved{Whale: fake.Release}})
	look := func() {
		t.Helper()
		d.press(ui.Cmd, ui.KeyY)
		if !d.inGallery() {
			t.Fatal("Cmd+Y 没有打开画廊")
		}
	}
	look()
	for name, k := range map[string]ui.Key{"回车": ui.KeyEnter, "删除": ui.KeyBackspace} {
		d.press(ui.Cmd, k)
		if got := d.request(t).Verdict; got != approvals.Pending {
			t.Fatalf("画廊开着按 Cmd+%s，审批变成了 %q", name, got)
		}
	}
	for _, id := range []string{"approve", "deny"} {
		if d.command(t, id) {
			t.Errorf("画廊开着，菜单里的 %s 没有置灰", id)
		}
	}
	if !d.inGallery() {
		t.Fatal("按审批的快捷键把画廊关了")
	}
	d.press(ui.Cmd, ui.Key1)
	if d.inGallery() {
		t.Error("Cmd+1 没有先关画廊")
	}
	if got, want := d.title(t), d.world.Services().Whales.Whales()[0].Name; got[:len(want)] != want {
		t.Errorf("Cmd+1 到了 %q，期望 %s", got, want)
	}

	d = open(t, setup{world: world, gallery: true, saved: app.Saved{Whale: fake.Release}})
	look()
	d.press(ui.Cmd, ui.KeyK)
	if d.inGallery() {
		t.Error("Cmd+K 没有先关画廊")
	}
	d.press(0, ui.KeyEscape)
	look()
	d.press(ui.Cmd, ui.KeyW)
	if d.inGallery() {
		t.Error("Cmd+W 没有关画廊")
	}
	look()
	d.press(0, ui.KeyEscape)
	if d.inGallery() {
		t.Error("Esc 没有关画廊")
	}
	if got := d.request(t).Verdict; got != approvals.Pending {
		t.Errorf("关画廊时审批变成了 %q", got)
	}
}

// 画廊的键都在菜单里，只在画廊开着时出现，藏着时也不认它们的快捷键。
func TestTheGalleryHasItsMenu(t *testing.T) {
	world, _ := owned(t)
	d := open(t, setup{world: world, gallery: true, saved: app.Saved{Whale: fake.Release}})
	shown := func() map[string]bool {
		out := map[string]bool{}
		for _, g := range d.win.Commands() {
			for _, c := range g.Commands {
				if c.Shown != nil {
					out[c.ID] = ui.Untrack(c.Shown)
				}
			}
		}
		return out
	}
	want := []string{"gallery-previous", "gallery-next", "gallery-strip", "gallery-actual", "gallery-squares", "gallery-overview", "gallery-info", "gallery-open", "gallery-reveal", "gallery-copy", "gallery-close"}
	for _, id := range want {
		if on, ok := shown()[id]; !ok || on {
			t.Errorf("画廊关着，菜单里的 %s：有 %v，出现 %v", id, ok, on)
		}
	}
	d.press(ui.Cmd, ui.KeyY)
	for _, id := range want {
		if !shown()[id] {
			t.Errorf("画廊开着，菜单里没有 %s", id)
		}
	}
	at := func() string { return ui.Untrack(d.win.Gallery.Path) }
	first := at()
	if !d.command(t, "gallery-next") || at() == first {
		t.Error("菜单里的下一个文件没有翻页")
	}
	if !d.command(t, "gallery-previous") || at() != first {
		t.Error("菜单里的上一个文件没有翻回来")
	}
	d.command(t, "gallery-copy")
	if d.Clipboard() != first {
		t.Errorf("拷贝路径拷了 %q", d.Clipboard())
	}
	d.command(t, "gallery-close")
	d.Advance(settle)
	if d.inGallery() {
		t.Error("菜单里的关闭预览没有关画廊")
	}
}

// 画廊开着时 ⌘+ ⌘- ⌘0 缩放图片，不动对话的字号，菜单项的名字跟着换。关了画廊又是字号。
func TestTheGalleryZoomsWithTheTextKeys(t *testing.T) {
	world, _ := owned(t)
	d := open(t, setup{world: world, gallery: true, saved: app.Saved{Whale: fake.Release}})
	title := func(id string) string {
		for _, g := range d.win.Commands() {
			for _, c := range g.Commands {
				if c.ID == id {
					return ui.Untrack(c.Title)
				}
			}
		}
		t.Fatalf("没有 %s", id)
		return ""
	}
	text := ui.Untrack(d.win.Text.Get)
	before := map[string]string{}
	for _, id := range []string{"bigger", "smaller", "standard"} {
		before[id] = title(id)
	}
	d.press(ui.Cmd, ui.KeyY)
	d.Advance(time.Second)
	for id, was := range before {
		if title(id) == was {
			t.Errorf("画廊开着，%s 还叫 %q", id, was)
		}
	}
	if !d.command(t, "bigger") || ui.Untrack(d.win.Text.Get) != text {
		t.Errorf("画廊开着，放大改了字号：%v 变成 %v", text, ui.Untrack(d.win.Text.Get))
	}
	d.press(ui.Cmd, ui.KeyEqual)
	if ui.Untrack(d.win.Text.Get) != text {
		t.Errorf("画廊开着，Cmd+= 改了字号")
	}
	d.press(0, ui.KeyEscape)
	d.Advance(settle)
	for id, was := range before {
		if title(id) != was {
			t.Errorf("画廊关了，%s 叫 %q，应当回到 %q", id, title(id), was)
		}
	}
	d.press(ui.Cmd, ui.KeyEqual)
	if ui.Untrack(d.win.Text.Get) == text {
		t.Error("画廊关了，Cmd+= 没有放大字")
	}
}

// 画廊里网页和别的文件在同一排里，翻到就在那里跑，翻走就停。交它的那头鲸鱼也带着：没人看过的这一版，
// 你看完了应用会再看一次。
func TestTheGalleryRunsAWebPage(t *testing.T) {
	v := atLantern(t, setup{gallery: true}, func(string) files.Page { return files.Page{} })
	if err := v.Click("快速查看 五天行程.md"); err != nil {
		t.Fatal(err)
	}
	v.Advance(settle)
	if len(v.ran) != 0 {
		t.Fatal("还没翻到，网页就跑了")
	}
	on, off := ui.KeyRight, ui.KeyLeft
	if !ui.Untrack(func() bool { return v.win.Gallery.CanTurn(1) }) {
		on, off = off, on
	}
	v.press(0, on)
	v.waitFor(t, "网页跑起来", func() bool { return len(v.ran) == 1 })
	if !v.inGallery() || !strings.HasSuffix(ui.Untrack(v.win.Gallery.Path), lantern) || !strings.HasSuffix(v.last().path, lantern) {
		t.Fatalf("翻到网页：画廊开着 %v，停在 %s", v.inGallery(), ui.Untrack(v.win.Gallery.Path))
	}
	web := v.draws(t)
	v.shoot(t, "gallery-web")
	if v.WebViewAt(ui.Point{X: 620, Y: 400}) != ui.NativeWebView(web) {
		t.Error("网页收不到按在它上面的")
	}
	first := v.last()
	v.press(0, off)
	v.Advance(settle)
	if first.closed != 1 || strings.HasSuffix(ui.Untrack(v.win.Gallery.Path), lantern) {
		t.Errorf("翻走了，网页关了 %d 次", first.closed)
	}
	if len(v.seer.again) != 1 || !strings.HasSuffix(v.seer.again[0], lantern) {
		t.Errorf("看完没人看过的网页，应用再看的是 %q", v.seer.again)
	}
	v.press(0, on)
	v.Advance(settle)
	if len(v.ran) != 2 {
		t.Fatalf("翻回来，网页跑了 %d 次", len(v.ran))
	}
	v.draws(t)
	v.press(0, ui.KeyEscape)
	v.Advance(settle)
	if v.inGallery() || v.last().closed != 1 {
		t.Errorf("Esc 以后画廊开着 %v，网页关了 %d 次", v.inGallery(), v.last().closed)
	}
	v.tidy(t)
}

// waitFor 等画廊在旁边读完文件。
func (d *desk) waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); {
		if time.Now().After(end) {
			t.Fatalf("等不到%s", what)
		}
		time.Sleep(5 * time.Millisecond)
		d.Advance(settle)
	}
}

// ⌘W 只关画廊，窗口留着。点红灯收起窗口，画廊一起关。
func TestTheWindowShutsTheGallery(t *testing.T) {
	world, _ := owned(t)
	d := open(t, setup{world: world, gallery: true, saved: app.Saved{Whale: fake.Release}})
	var kept bool
	for _, keys := range []bool{true, false} {
		d.press(ui.Cmd, ui.KeyY)
		if !d.inGallery() {
			t.Fatal("Cmd+Y 没有打开画廊")
		}
		kept = d.win.Shut(keys)
		d.Advance(settle)
		if d.inGallery() || kept != keys {
			t.Errorf("按键收窗口 %v：画廊还开着 %v，窗口留着 %v", keys, d.inGallery(), kept)
		}
	}
}

// 画廊推进来盖住的中栏和右栏，读屏不念，和任务那一页一样。左栏照旧念。
func TestTheGalleryHidesWhatItCoversFromVoiceOver(t *testing.T) {
	world, _ := owned(t)
	d := open(t, setup{world: world, gallery: true, saved: app.Saved{Whale: fake.Release}})
	covered := func() (out []string) {
		for _, a := range d.AccessAll() {
			if strings.HasSuffix(a.Name, "说说这个文件") { // 画廊自己底下的输入框，不是盖住的
				continue
			}
			if strings.HasPrefix(a.Name, "跟") && a.Role == ui.RoleTextField || a.Name == "关于这头鲸鱼" {
				out = append(out, a.Name)
			}
		}
		return out
	}
	if len(covered()) < 2 {
		t.Fatalf("画廊没开的时候就念不到输入框和右栏：%q", covered())
	}
	d.press(ui.Cmd, ui.KeyY)
	if !d.inGallery() {
		t.Fatal("Cmd+Y 没有打开画廊")
	}
	if got := covered(); len(got) > 0 {
		t.Errorf("画廊开着，读屏还念得到盖住的 %q", got)
	}
	if _, ok := d.AccessNamed("新目标"); !ok {
		t.Error("画廊开着，左栏读屏念不到了")
	}
}
