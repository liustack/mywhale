package app_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/browse"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

const booking = "booking.example"

func clicking(done bool) browse.State {
	return browse.State{Site: booking, Working: true, Doing: browse.Clicking, Words: "确认预订", Done: done, Changes: 1}
}

// looks 报告右栏里有没有那张画面，要的话等它一会儿。
func (d *desk) looks(want bool) bool {
	for range 50 {
		d.Advance(20 * time.Millisecond)
		if _, ok := d.AccessByRole(ui.RoleButton, booking+" 现在的画面"); ok == want {
			return ok
		}
		time.Sleep(time.Millisecond)
	}
	return !want
}

// 一头鲸鱼在用浏览器，胶囊写着在哪个网站。点一下，右栏露出这一步和网页的画面，点画面去看它的窗口。
func TestTheCapsuleSaysWhichSiteAWhaleIsOn(t *testing.T) {
	d := calm(t, setup{still: true, saved: app.Saved{HideInspector: true}}, fake.Tokyo)
	d.world.Surf(fake.Tokyo, clicking(false), shopPage())
	d.Advance(time.Second)
	if !d.HasText("正在浏览 " + booking) {
		t.Fatalf("胶囊没写在哪个网站：%q", d.Texts())
	}
	d.ClickAt(d.capsule(t).Center())
	d.Advance(time.Second)
	if !d.HasText(booking) || !d.HasText("正要点「确认预订」") {
		t.Fatalf("点了胶囊，右栏没说它在做什么：%q", d.Texts())
	}
	if !d.looks(true) {
		t.Fatal("没有网页的画面")
	}
	if n := d.world.Shown(); n != 0 {
		t.Errorf("没点就去看了窗口 %d 次", n)
	}
	d.tap(t, booking+" 现在的画面")
	if n := d.world.Shown(); n != 1 {
		t.Errorf("点了画面，去看了窗口 %d 次", n)
	}
	d.world.Surf(fake.Tokyo, clicking(true), shopPage())
	d.Advance(time.Second)
	if !d.HasText("点了「确认预订」") {
		t.Errorf("点完了还写着 %q", d.Texts())
	}
	// 这一页看不得，画面收走，字还在。
	d.world.Surf(fake.Tokyo, browse.State{Site: booking, Working: true, Doing: browse.Reading, Done: true, Changes: 2}, nil)
	if d.looks(false) || !d.HasText("正在看") {
		t.Errorf("看不得的一页还放着画面：%q", d.Texts())
	}
	d.world.Surf(fake.Tokyo, clicking(true), shopPage())
	d.looks(true)
	d.tap(t, "我来")
	if d.looks(false) || !d.HasText("你在用，它在等") || d.HasText("正在浏览 "+booking) || d.HasText("点了「确认预订」") {
		t.Errorf("接过来以后写着 %q", d.Texts())
	}
	d.tap(t, "交还")
	// 它做完了，网页还开着：说得出在哪个网站，不再放画面。
	d.world.Surf(fake.Tokyo, browse.State{Site: booking}, shopPage())
	if d.looks(false) || !d.HasText(booking) || d.HasText("正在浏览 "+booking) {
		t.Errorf("做完以后写着 %q", d.Texts())
	}
	d.tidy(t)
}

// 没人看着右栏里的这头鲸鱼，就不去拍它的网页。看着的时候隔一会儿拍一张。
func TestNobodyLooksAtAPageThatIsNotShown(t *testing.T) {
	d := calm(t, setup{still: true, saved: app.Saved{HideInspector: true}}, fake.Tokyo)
	d.world.Surf(fake.Tokyo, clicking(true), shopPage())
	took := func(what string, least, most int) {
		t.Helper()
		d.Advance(100 * time.Millisecond)
		time.Sleep(20 * time.Millisecond) // 已经在路上的那一张
		d.Advance(100 * time.Millisecond)
		was := d.world.Views()
		for range 12 {
			d.Advance(time.Second)
			time.Sleep(10 * time.Millisecond)
		}
		if n := d.world.Views() - was; n < least || n > most {
			t.Errorf("%s，12 秒里拍了 %d 张，该是 %d 到 %d", what, n, least, most)
		}
	}
	took("右栏收着", 0, 0)
	if n := d.world.Views(); n != 0 {
		t.Errorf("右栏一直收着，拍了 %d 张", n)
	}
	d.ClickAt(d.capsule(t).Center())
	took("右栏开着", 2, 5)
	d.SetWindowHidden(true)
	took("窗口看不见", 0, 0)
	d.SetWindowHidden(false)
	took("窗口又露出来", 2, 5)
	d.world.Surf(fake.Main, clicking(true), shopPage())
	d.world.Surf(fake.Tokyo, browse.State{}, nil)
	took("在用的是另一头", 0, 0)
	d.world.Surf(fake.Tokyo, browse.State{Site: booking, Working: true, Held: true}, shopPage())
	took("在你手上", 0, 0)
	d.world.Surf(fake.Tokyo, browse.State{Site: booking}, shopPage())
	took("它没在用", 0, 0)
	d.tidy(t)
}

// TestTourBrowserWatch 把用浏览器时的几种样子各拍一张，给人看，不比对。
func TestTourBrowserWatch(t *testing.T) {
	if shots() == "" {
		t.Skip("要看图才跑")
	}
	for _, lang := range []string{"zh-Hans", "en"} { // 说过英文以后，日期就一直是英文的
		for _, dark := range []bool{false, true} {
			tag := map[bool]string{false: "-light", true: "-dark"}[dark]
			t.Run(lang+tag, func(t *testing.T) {
				apptest.In(t, lang)
				d := calm(t, setup{still: true, dark: dark, lang: lang, w: theme.WindowWidth, h: theme.WindowHeight}, fake.Tokyo)
				look := func(name string, s browse.State) {
					d.world.Surf(fake.Tokyo, s, shopPage())
					for range 20 {
						d.Advance(50 * time.Millisecond)
						time.Sleep(time.Millisecond)
					}
					d.shoot(t, "browsing-"+name+"-"+lang+tag)
				}
				long := clicking(false)
				long.Words = "确认预订并同意这家酒店的取消政策和入住须知"
				look("click", clicking(false))
				look("click-long", long)
				look("read", browse.State{Site: "www.a-rather-long-name-of-a-shop.example", Working: true, Doing: browse.Reading, Done: true, Changes: 2})
				look("held", browse.State{Site: booking, Held: true})
				look("idle", browse.State{Site: booking})
			})
		}
	}
}
