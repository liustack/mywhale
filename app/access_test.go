package app_test

import (
	"bytes"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// around 是一个控件连它外面那圈焦点环的像素，窗口是 scale 倍的。
func (d *desk) around(r ui.Rect, scale int) []byte {
	const ring = 4
	img := d.Image()
	at := image.Rect(int(r.X-ring)*scale, int(r.Y-ring)*scale, int(r.X+r.W+ring)*scale, int(r.Y+r.H+ring)*scale).Intersect(img.Bounds())
	var out []byte
	for y := at.Min.Y; y < at.Max.Y; y++ {
		out = append(out, img.Pix[img.PixOffset(at.Min.X, y):img.PixOffset(at.Max.X, y)]...)
	}
	return out
}

func (d *desk) focused() (ui.AccessInfo, bool) {
	for _, a := range d.AccessAll() {
		if a.Focused {
			return a, true
		}
	}
	return ui.AccessInfo{}, false
}

// 不碰鼠标走一圈：从左到右，每一站都有名字、看得见焦点在哪，不藏在工具栏或输入区底下。
func TestTabWalksTheWindow(t *testing.T) {
	for name, saved := range map[string]app.Saved{
		"在忙": {Whale: fake.Main}, "等你验收": {Whale: fake.Builds}, "卡住": {Whale: fake.Accounts}, "没说过话": {Whale: fake.Newborn},
	} {
		t.Run(name, func(t *testing.T) {
			d := open(t, setup{history: 20, saved: saved, still: true})
			d.SetScale(1) // 每按一下都要看整个窗口的图，只看环在不在，一倍的够了
			d.UseScreenReader()
			type stop struct {
				name string
				role ui.AccessRole
			}
			seen := map[stop]int{}
			var places []int
			var was ui.AccessInfo
			var lit []byte
			for range 80 {
				d.press(0, ui.KeyTab)
				a, ok := d.focused()
				if !ok {
					t.Fatalf("按了 Tab，焦点不见了，上一站是 %q", was.Name)
				}
				if a.Name == "" {
					t.Errorf("在 %+v 的那一站没有名字", a.Bounds)
				}
				if lit != nil && was.Role != ui.RoleTextField { // 输入框里有光标，不另画环
					for _, old := range d.AccessAll() {
						if old.Name == was.Name && old.Bounds == was.Bounds && bytes.Equal(d.around(was.Bounds, 1), lit) {
							t.Errorf("焦点在「%s」上时看不出来", was.Name)
						}
					}
				}
				was, lit = a, d.around(a.Bounds, 1)
				k := stop{a.Name, a.Role}
				if seen[k]++; seen[k] > 2 {
					break
				}
				place := 2 // 对话
				switch {
				case a.Bounds.X < theme.SidebarWidth:
					place = 0
				case a.Bounds.Y < theme.BarHeight/2 && a.Bounds.H <= theme.Capsule: // 工具栏，连同钉在右上角、盖在右栏上面的开关
					place = 1
				case a.Bounds.X > theme.WindowWidth-theme.InspectorWidth-theme.Grip:
					place = 3
				case a.Bounds.Y < theme.BarHeight:
					t.Errorf("「%s」走到时在 %v，藏在工具栏底下", a.Name, a.Bounds.Y)
				}
				if len(places) == 0 || places[len(places)-1] != place {
					places = append(places, place)
				}
			}
			// 从哪开始不要紧，转着圈往右走就对。
			for i := 1; i < len(places); i++ {
				if places[i] < places[i-1] && places[i] != 0 {
					t.Errorf("走的次序是 %v，不是从左到右", places)
					break
				}
			}
		})
	}
}

// 系统的三个辅助设置各管各的，开着应用改也立刻生效，关掉就回到原样。
func TestSystemSettingsTakeAtOnce(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Builds}, history: 20, still: true}) // 挑一头没在忙的，转圈照转，两张没法比
	if d.Animating() {
		t.Error("减弱了动态效果，还有东西在动")
	}
	usual := d.Image().Pix
	for name, p := range map[string]ui.Preferences{
		"contrast": {ReduceMotion: true, HighContrast: true}, "opaque": {ReduceMotion: true, ReduceTransparency: true},
	} {
		d.SetPreferences(p)
		d.Advance(time.Second)
		d.shoot(t, "system-"+name)
		if bytes.Equal(d.Image().Pix, usual) {
			t.Errorf("开了 %s，画面没变", name)
		}
		d.SetPreferences(ui.Preferences{ReduceMotion: true})
		d.Advance(time.Second)
		if !bytes.Equal(d.Image().Pix, usual) {
			t.Errorf("关了 %s，没回到原样", name)
		}
	}
}

// 它在写的时候，读屏按整句念，不逐字打断，也不念排版的记号。
func TestRepliesAreReadBySentence(t *testing.T) {
	d := open(t, setup{history: 20, saved: app.Saved{Whale: fake.Builds}, still: true})
	d.UseScreenReader()
	d.Frame()
	d.Announcements()
	d.Type("今晚看看")
	d.Key(0, ui.KeyEnter)
	var heard []string
	for range 200 {
		d.step(1)
		heard = append(heard, d.Announcements()...)
	}
	if len(heard) == 0 {
		t.Fatal("什么都没念")
	}
	for _, words := range heard {
		if len([]rune(words)) < 4 || strings.ContainsAny(words, "`*|") {
			t.Errorf("念了 %q", words)
		}
	}
	if !strings.HasSuffix(heard[0], "。") {
		t.Errorf("第一句没念完：%q", heard[0])
	}
}
