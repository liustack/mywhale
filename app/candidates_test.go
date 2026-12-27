package app_test

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/gallery"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// TestCandidates 拍给用户挑的那几处，前后各一张，浅色深色各一套。不比对。
// 设了 MYWHALE_LOOK 才跑，值是放图的文件夹。MYWHALE_LOOK_AS 写进文件名，说是哪一版（before、after、A、B……），
// MYWHALE_LOOK_ONLY 只拍名字以它开头的几张。挑定以后连同 app/trial 一起删掉。
func TestCandidates(t *testing.T) {
	dir := os.Getenv("MYWHALE_LOOK")
	if dir == "" {
		t.Skip("要看图才跑")
	}
	as, only := os.Getenv("MYWHALE_LOOK_AS"), os.Getenv("MYWHALE_LOOK_ONLY")
	save := func(t *testing.T, name string, img image.Image) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}
	// cut 是窗口里的一块，按点给，图是两倍。
	cut := func(img *image.RGBA, r ui.Rect) image.Image {
		if r.W == 0 {
			return img
		}
		return img.SubImage(image.Rect(int(r.X*2), int(r.Y*2), int((r.X+r.W)*2), int((r.Y+r.H)*2)))
	}
	type shot struct {
		name string
		h    float32
		part ui.Rect
		show func(t *testing.T, dark bool, h float32) *desk
	}
	at := func(whale int64, do func(d *desk)) func(t *testing.T, dark bool, h float32) *desk {
		return func(t *testing.T, dark bool, h float32) *desk {
			d := open(t, setup{dark: dark, h: h, w: theme.WindowWidth, still: true, world: fake.Calm(func() time.Time { return noon }, 40), saved: app.Saved{Whale: whale}})
			if do != nil {
				do(d)
			}
			d.Advance(settle)
			return d
		}
	}
	busy := func(whale int64, do func(d *desk)) func(t *testing.T, dark bool, h float32) *desk {
		return func(t *testing.T, dark bool, h float32) *desk {
			d := open(t, setup{dark: dark, h: h, w: theme.WindowWidth, still: true, world: fake.New(func() time.Time { return noon }, 40), saved: app.Saved{Whale: whale}})
			if do != nil {
				do(d)
			}
			d.Advance(settle)
			return d
		}
	}
	right := ui.Rect{X: theme.WindowWidth - theme.InspectorWidth - 1, Y: 0, W: theme.InspectorWidth + 1, H: theme.WindowHeight}
	shots := []shot{
		{name: "1-cards-tray", h: 1900, show: busy(0, func(d *desk) { d.Key(ui.Cmd|ui.Shift, ui.KeyI) })},
		{name: "1-cards-release", show: busy(fake.Release, nil)},
		{name: "1-cards-task", show: busy(fake.Builds, nil)},
		{name: "1-cards-goal", show: at(fake.Tokyo, func(d *desk) {
			d.world.ClaimDone(fake.Tokyo, "机票和酒店都订好了，行程表也排完了。", true,
				approvals.Proof{What: "五天行程.md", Passed: true}, approvals.Proof{What: "https://example.com/booking", Why: locales.TaskWhyLink()})
		})},
		{name: "1-panel", part: right, show: busy(fake.Tokyo, nil)},
		{name: "1-panel-main", part: right, show: busy(fake.Main, nil)},
		{name: "1-question", show: busy(fake.Main, nil)},
		{name: "1-routine", part: right, show: busy(fake.Builds, func(d *desk) { d.tap(t, "跑一遍构建"); d.Advance(settle) })},
		{name: "1-fresh", show: at(fake.Main, func(d *desk) { d.press(ui.Cmd, ui.KeyN) })},
		{name: "2-sidebar", part: ui.Rect{W: theme.SidebarWidth + 160, H: 520}, show: busy(fake.Main, nil)},
		{name: "3-icon", part: ui.Rect{X: theme.WindowWidth - 420, W: 420, H: 120}, show: busy(fake.Main, nil)},
		{name: "4-plus-chat", show: at(fake.Release, func(d *desk) {
			d.SetSystemMenus(false)
			d.Click(locales.ChatAttach())
		})},
		{name: "4-plus-fresh", show: at(fake.Main, func(d *desk) {
			d.press(ui.Cmd, ui.KeyN)
			d.Advance(settle)
			d.SetSystemMenus(false)
			d.Click(locales.ChatAttach())
		})},
		{name: "4-folder-chat", show: at(fake.Release, func(d *desk) { pickFolder(t, d) })},
		{name: "4-folder-fresh", show: at(fake.Main, func(d *desk) {
			d.press(ui.Cmd, ui.KeyN)
			d.Advance(settle)
			pickFolder(t, d)
		})},
		{name: "5-thumbs", show: gallery5(0)},
		{name: "5-stage-paper", show: gallery5(2)},
	}
	for _, sh := range shots {
		if only != "" && !strings.HasPrefix(sh.name, only) {
			continue
		}
		for _, dark := range []bool{false, true} {
			tag := map[bool]string{false: "light", true: "dark"}[dark]
			t.Run(sh.name+"-"+tag, func(t *testing.T) {
				h := sh.h
				if h == 0 {
					h = theme.WindowHeight
				}
				d := sh.show(t, dark, h)
				name := sh.name + "-" + tag
				if as != "" {
					name = sh.name + "-" + as + "-" + tag
				}
				save(t, name, cut(d.Image(), sh.part))
			})
		}
	}
}

// pickFolder 点输入区的加号，在菜单里挑「文件夹…」，选的是一个真有的文件夹。
func pickFolder(t *testing.T, d *desk) {
	dir := filepath.Join(t.TempDir(), "三月发票")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d.win.PickFolder = func() string { return dir }
	if err := d.Click(locales.ChatAttach()); err != nil {
		t.Fatal(err)
	}
	if err := d.ChooseMenuItem(locales.ChatAttachFolder()); err != nil {
		t.Fatal(err)
	}
	for range 50 {
		time.Sleep(2 * time.Millisecond)
		d.Advance(20 * time.Millisecond)
	}
}

// gallery5 打开画廊，每种文件都有一个，往后翻 turns 个。
func gallery5(turns int) func(t *testing.T, dark bool, h float32) *desk {
	return func(t *testing.T, dark bool, h float32) *desk {
		world, _ := owned(t)
		world.Exhibit()
		d := openWith(t, setup{dark: dark, h: h, w: theme.WindowWidth, still: true, world: world, saved: app.Saved{Whale: fake.Main}}, func(w *app.Window) {
			w.UseGallery(gallery.Options{Kinds: lookKind})
		})
		d.press(ui.Cmd, ui.KeyY)
		for range turns {
			d.press(0, ui.KeyRight)
		}
		d.Advance(settle)
		return d
	}
}

// lookKind 给画廊里每种文件一张像样的画面，不碰系统的视图：照片、白底的图、竖的一页纸、横的视频。
func lookKind(path string) gallery.Kind {
	if strings.HasSuffix(path, ".html") {
		return gallery.System(path)
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".xlsx" || ext == ".csv" { // 没有画面，只有访达里的图标
		return gallery.Kind{Name: "look" + ext, Icon: func(string, int) (image.Image, error) { return icon(256), nil }}
	}
	w, h, paper := 1200, 800, false
	draw := photo
	switch ext {
	case ".pdf", ".docx", ".pptx", ".md", ".txt":
		w, h, paper, draw = 850, 1100, true, sheetOf
		if ext == ".pptx" {
			w, h, draw = 1600, 900, slide
		}
	case ".png":
		w, h, draw = 1400, 760, chart
		if strings.Contains(path, "深色") {
			draw = dimChart
		}
	case ".mov", ".mp4":
		w, h, draw = 1920, 1080, film
	}
	return gallery.Kind{Name: "look" + ext, Paper: paper, Measure: func(string) (gallery.Measure, error) {
		return gallery.Measure{W: float32(w) / 2, H: float32(h) / 2, Pixels: max(w, h), Pages: 1}, nil
	}, Still: func(string, int) (image.Image, error) { return draw(w, h), nil }}
}

func fill(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	draw.Draw(img, r, &image.Uniform{c}, image.Point{}, draw.Src)
}

// sheetOf 是白纸上一个标题和几段字。
func sheetOf(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(img, img.Rect, color.RGBA{255, 255, 255, 255})
	ink := color.RGBA{60, 60, 60, 255}
	fill(img, image.Rect(90, 100, 520, 140), ink)
	y := 200
	for i := range 26 {
		end := w - 90 - (i%5)*60
		if i%6 == 5 {
			y += 28
			continue
		}
		fill(img, image.Rect(90, y, end, y+12), color.RGBA{150, 150, 150, 255})
		y += 32
	}
	return img
}

// slide 是一张白底的幻灯片。
func slide(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(img, img.Rect, color.RGBA{255, 255, 255, 255})
	fill(img, image.Rect(120, 140, 1000, 220), color.RGBA{30, 30, 30, 255})
	fill(img, image.Rect(120, 300, 760, 330), color.RGBA{140, 140, 140, 255})
	fill(img, image.Rect(120, 370, 700, 400), color.RGBA{140, 140, 140, 255})
	fill(img, image.Rect(1040, 300, 1480, 760), color.RGBA{0, 122, 255, 255})
	return img
}

// chart 是白底上的柱状图，白的地方贴着边。
func chart(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(img, img.Rect, color.RGBA{255, 255, 255, 255})
	for i := range 6 {
		x := 140 + i*200
		top := 160 + (i*97)%320
		fill(img, image.Rect(x, top, x+70, h-120), color.RGBA{142, 150, 165, 255})
		fill(img, image.Rect(x+80, top+120, x+130, h-120), color.RGBA{38, 92, 140, 255})
	}
	fill(img, image.Rect(100, h-120, w-100, h-116), color.RGBA{200, 200, 200, 255})
	return img
}

// dimChart 是深底上的柱状图。
func dimChart(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(img, img.Rect, color.RGBA{30, 30, 32, 255})
	for i := range 6 {
		x := 140 + i*200
		top := 160 + (i*97)%320
		fill(img, image.Rect(x, top, x+70, h-120), color.RGBA{120, 128, 140, 255})
		fill(img, image.Rect(x+80, top+120, x+130, h-120), color.RGBA{60, 140, 210, 255})
	}
	return img
}

// photo 是一张从天到海的照片。
func photo(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		f := float64(y) / float64(h)
		c := color.RGBA{uint8(255 - 180*f), uint8(170 + 40*f), uint8(120 + 120*f), 255}
		if y > h*3/5 {
			c = color.RGBA{uint8(20 + 30*f), uint8(80 + 40*f), uint8(140 + 60*f), 255}
		}
		fill(img, image.Rect(0, y, w, y+1), c)
	}
	fill(img, image.Rect(w*2/3, h/5, w*2/3+90, h/5+90), color.RGBA{255, 236, 180, 255})
	return img
}

// film 是视频的第一帧，暗的。
func film(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill(img, img.Rect, color.RGBA{28, 30, 40, 255})
	fill(img, image.Rect(w/4, h/3, w*3/4, h*2/3), color.RGBA{180, 90, 200, 255})
	return img
}

// icon 是一张表格文件的图标：白纸，几道格子线。
func icon(n int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	fill(img, image.Rect(n/5, n/10, n*4/5, n*9/10), color.RGBA{250, 250, 250, 255})
	for y := n / 5; y < n*8/10; y += n / 10 {
		fill(img, image.Rect(n/4, y, n*3/4, y+3), color.RGBA{60, 170, 90, 255})
	}
	return img
}
