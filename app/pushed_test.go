package app_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// 看源码是只读的文字，盖在网页上，再按回到网页，网页没有重跑。
func TestTheSourceOfAPage(t *testing.T) {
	for name, inGallery := range map[string]bool{"单独一页": false, "画廊": true} {
		t.Run(name, func(t *testing.T) {
			v := atLantern(t, setup{gallery: inGallery}, nil)
			v.press1(t)
			v.waitFor(t, "网页跑起来", func() bool { return len(v.ran) == 1 })
			web := v.draws(t)
			mid := ui.Point{X: 620, Y: 400}
			if err := v.Click("看源码"); err != nil {
				t.Fatal(err)
			}
			v.Advance(settle)
			v.shoot(t, "source-"+map[bool]string{true: "gallery", false: "page"}[inGallery])
			if v.WebViewAt(mid) != nil {
				t.Error("看着源码，按下去的还是网页收到")
			}
			field := false
			for _, a := range v.AccessAll() {
				field = field || a.Name == lantern && a.Role == ui.RoleTextField
			}
			if !field {
				t.Error("没有源码")
			}
			v.press(ui.Cmd, ui.KeySlash)
			v.Advance(settle)
			if v.WebViewAt(mid) != ui.NativeWebView(web) || len(v.ran) != 1 {
				t.Errorf("回不到网页，它跑了 %d 次", len(v.ran))
			}
			v.tidy(t)
		})
	}
}

// 铺满窗口：左栏、缩略图、输入框都让开，头留着，红绿灯在那里。Esc 先还原，再按才退。
func TestAPageFillsTheWindow(t *testing.T) {
	for name, inGallery := range map[string]bool{"单独一页": false, "画廊": true} {
		t.Run(name, func(t *testing.T) {
			v := atLantern(t, setup{gallery: inGallery}, nil)
			v.press1(t)
			v.waitFor(t, "网页跑起来", func() bool { return len(v.ran) == 1 })
			web := v.draws(t)
			if err := v.Click("铺满窗口"); err != nil {
				t.Fatal(err)
			}
			v.Advance(settle)
			v.shoot(t, "filled-"+map[bool]string{true: "gallery", false: "page"}[inGallery])
			for _, at := range []ui.Point{{X: 2, Y: theme.BarHeight + 2}, {X: theme.WindowWidth - 2, Y: theme.WindowHeight - 2}} {
				if v.WebViewAt(at) != ui.NativeWebView(web) {
					t.Errorf("网页没铺到 %v", at)
				}
			}
			back, _ := v.AccessNamed("返回")
			if back.Bounds.X < 78 {
				t.Errorf("返回在 %v，压着红绿灯", back.Bounds)
			}
			for _, a := range v.AccessAll() {
				if strings.HasSuffix(a.Name, "左栏") && a.Bounds.W > 0 && a.Bounds.Y < theme.BarHeight {
					t.Errorf("「%s」还在头上", a.Name)
				}
			}
			v.press(0, ui.KeyEscape)
			v.Advance(settle)
			if !v.here() || v.WebViewAt(ui.Point{X: 2, Y: 400}) != nil {
				t.Fatal("Esc 没有还原")
			}
			v.press(0, ui.KeyEscape)
			v.Advance(settle)
			if v.here() || len(v.ran) != 1 {
				t.Errorf("再按 Esc，还开着 %v，网页跑了 %d 次", v.here(), len(v.ran))
			}
		})
	}
}

// 鲸鱼照你说的改了文件，开着的网页自己换成新的。
func TestAnOpenPageFollowsItsFile(t *testing.T) {
	for name, inGallery := range map[string]bool{"单独一页": false, "画廊": true} {
		t.Run(name, func(t *testing.T) {
			v := atLantern(t, setup{gallery: inGallery}, nil)
			v.press1(t)
			v.waitFor(t, "网页跑起来", func() bool { return len(v.ran) == 1 })
			v.draws(t)
			v.Advance(3 * time.Second)
			if len(v.ran) != 1 {
				t.Fatalf("文件没变，网页跑了 %d 次", len(v.ran))
			}
			path := v.last().path
			was, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.WriteFile(path, was, 0o600) })
			if err := os.WriteFile(path, append(was, "<!-- 红一点 -->"...), 0o600); err != nil {
				t.Fatal(err)
			}
			v.waitFor(t, "网页换成新的", func() bool { return len(v.ran) == 2 })
			if v.ran[0].closed != 1 {
				t.Errorf("旧的那次关了 %d 次", v.ran[0].closed)
			}
		})
	}
}
