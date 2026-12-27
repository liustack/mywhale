package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/fake"
)

// 要你自己登录的那张卡片：先去窗口，去过了再说好了。做完一行收住，不写成「已批准」。
func TestTheCardToSignIn(t *testing.T) {
	d := calm(t, setup{still: true}, fake.Tokyo)
	d.world.Browse(fake.Tokyo, "booking.example")
	d.world.Yours(fake.Tokyo, "booking.example 要你登录", approvals.Yours{SignIn: true})
	d.Advance(time.Second)
	for _, want := range []string{"booking.example 要你登录", "去登录", "好了", "先不做"} {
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

// 待处理里说得清这件事要去浏览器里做，不写成等你批准。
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
	d.tap(t, "我来")
	if !d.HasText("你在用，它在等") {
		t.Errorf("接过来以后写着 %q", d.Texts())
	}
	d.shoot(t, "panel-held")
	d.tap(t, "交还")
	if d.world.Services().Browsers.Of(fake.Tokyo).Held {
		t.Error("交还了还在你手上")
	}
}
