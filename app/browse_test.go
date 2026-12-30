package app_test

import (
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/fake"
)

// 要你自己登录的那张卡片：先去窗口，去过了再说好了。做完一行收住，不写成「已批准」。
func TestTheCardToSignIn(t *testing.T) {
	d := calm(t, setup{still: true}, fake.Tokyo)
	d.world.Browse(fake.Tokyo, "booking.example")
	d.world.Yours(fake.Tokyo, "booking.example 要你登录", approvals.Yours{SignIn: true})
	d.Advance(time.Second)
	for _, want := range []string{"booking.example 要你登录", "去登录", "好了", "先不做", "以后再说"} {
		if !d.HasText(want) {
			t.Fatalf("没有「%s」：%q", want, d.Texts())
		}
	}
	if _, ok := d.starts("批准"); ok {
		t.Error("自己做的事不写批准")
	}
	d.shoot(t, "sign-in")
	d.tap(t, "去登录")
	if at := d.world.Services().Browsers.Of(fake.Tokyo); !at.Held {
		t.Errorf("去了还没交给你：%+v", at)
	}
	d.shoot(t, "sign-in-gone-there")
	d.tap(t, "好了")
	if !d.HasText("你做好了") || d.HasText("去登录") {
		t.Errorf("收住以后写着 %q", d.Texts())
	}
	d.shoot(t, "sign-in-done")
}

// shopPage 是一张假的网页：顶上一条，几行字，一颗按钮。
func shopPage() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 1280, 860))
	fill := func(x, y, w, h int, c color.Color) {
		draw.Draw(img, image.Rect(x, y, x+w, y+h), image.NewUniform(c), image.Point{}, draw.Src)
	}
	grey := color.RGBA{0xd8, 0xdb, 0xe0, 0xff}
	fill(0, 0, 1280, 860, color.White)
	fill(0, 0, 1280, 72, color.RGBA{0x1d, 0x4e, 0x89, 0xff})
	fill(80, 130, 480, 480, grey)
	for i, w := range []int{520, 420, 460, 300} {
		fill(620, 140+i*56, w, 24, grey)
	}
	fill(620, 420, 260, 72, color.RGBA{0xe0, 0x7a, 0x1f, 0xff})
	return img
}

// 要在网页上动手的卡片：说清是哪个网站、哪颗按钮，看得到那个网页。
func TestTheCardOfAButtonShowsThePage(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for name, r := range map[string]approvals.Request{
			"button": {Title: "在 booking.example 上点「确认预订」", Site: "booking.example", Picture: shopPage()},
			"site":   {Title: "在 booking.example 上动手", Why: "这件事做完之前，它在 booking.example 上填东西、点链接不再问你。点按钮、按回车还是每次都问。", Site: "booking.example", Raw: "{\n  \"text\": \"东京 3 月 28 日\"\n}", Picture: shopPage()},
			"box":    {Title: "booking.example 弹出一个框，点「好」", Why: "预订以后不能退，确定吗？", Site: "booking.example"},
		} {
			d := calm(t, setup{still: true, dark: dark}, fake.Tokyo)
			d.world.Asks(fake.Tokyo, r)
			d.Advance(time.Second)
			if _, pictured := d.AccessByRole(ui.RoleImage, "网页现在的样子"); !d.HasText(r.Title) || pictured != (r.Picture != nil) {
				t.Errorf("%s：没有标题或者图", name)
			}
			d.shoot(t, "browser-"+name+map[bool]string{false: "-light", true: "-dark"}[dark])
		}
	}
}

// 「需要你的」里说得清这件事要去浏览器里做，不写成等你批准。
func TestPendingSaysItIsInTheBrowser(t *testing.T) {
	d := calm(t, setup{still: true}, fake.Tokyo)
	d.world.Yours(fake.Tokyo, "booking.example 要你付款", approvals.Yours{})
	d.Advance(time.Second)
	for _, s := range d.Texts() {
		if strings.Contains(s, "等你批准") && strings.Contains(s, "booking.example") {
			t.Errorf("写着 %q", s)
		}
	}
}

// 右栏里你随时能接过来，接着的时候说得清它在等。
func TestTakingTheBrowserFromThePanel(t *testing.T) {
	d := calm(t, setup{still: true}, fake.Tokyo)
	if d.HasText("我来") {
		t.Fatal("没开着网页也有「我来」")
	}
	d.world.Browse(fake.Tokyo, "booking.example")
	d.Advance(time.Second)
	if !d.HasText("booking.example") {
		t.Fatalf("右栏里没说在哪个网站：%q", d.Texts())
	}
	d.shoot(t, "panel")
	d.tap(t, "看它的窗口，现在在 booking.example")
	if d.world.Services().Browsers.Of(fake.Tokyo).Held {
		t.Error("只是看一眼，不算接过来")
	}
	d.tap(t, "我来")
	if !d.HasText("你在用，它在等。") {
		t.Errorf("接过来以后写着 %q", d.Texts())
	}
	d.shoot(t, "panel-held")
	d.tap(t, "交还")
	if d.world.Services().Browsers.Of(fake.Tokyo).Held {
		t.Error("交还了还在你手上")
	}
}

// 两张要看暗色的：登录的卡片，和右栏里交在你手上的时候。
func TestTheBrowserInTheDark(t *testing.T) {
	d := calm(t, setup{still: true, dark: true}, fake.Tokyo)
	d.world.Browse(fake.Tokyo, "booking.example")
	d.world.Yours(fake.Tokyo, "booking.example 要你登录", approvals.Yours{SignIn: true})
	d.Advance(time.Second)
	d.shoot(t, "sign-in-dark")
	d.tap(t, "我来")
	if !d.HasText("你在用，它在等。") {
		t.Errorf("写着 %q", d.Texts())
	}
	d.shoot(t, "panel-held-dark")
}

// notes 是一张假的应用窗口：左边一列，右边几行字。
func notes() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 1200, 800))
	fill := func(x, y, w, h int, c color.Color) {
		draw.Draw(img, image.Rect(x, y, x+w, y+h), image.NewUniform(c), image.Point{}, draw.Src)
	}
	grey := color.RGBA{0xd8, 0xdb, 0xe0, 0xff}
	fill(0, 0, 1200, 800, color.White)
	fill(0, 0, 340, 800, color.RGBA{0xf2, 0xf2, 0xf4, 0xff})
	fill(16, 80, 308, 72, color.RGBA{0xff, 0xd9, 0x66, 0xff})
	for i, w := range []int{620, 540, 700, 380, 460} {
		fill(400, 110+i*64, w, 26, grey)
	}
	return img
}
