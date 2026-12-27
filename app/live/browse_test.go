package live_test

import (
	"testing"
	"time"

	"github.com/liustack/mywhale/connector/browsertest"
	"github.com/liustack/mywhale/engine/enginetest"
)

// 从一头鲸鱼碰到登录页，到你在窗口里登好、它接着做。
func TestSigningInFromTheWindow(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		d.Browser.Put("https://shop.test/account", browsertest.Site{Title: "Shop", Controls: []browsertest.Control{
			{Ref: "e4", Is: "textbox", Tag: "input", Attrs: map[string]string{"type": "password"}, Words: "Password"}}})
		d.must(d.sv.Connectors.SetBrowser(id, true))
		d.pass(3 * time.Second)
		d.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Theirs("browser", "browser_navigate", `{"url":"https://shop.test/account"}`)
			turn.Theirs("browser", "browser_hand_over", `{"for":"sign_in"}`)
			turn.Say("登好了")
		})
		d.say("看看我的订单")
		d.pass(time.Second)
		if d.ui.HasText("批准") {
			d.press("批准")
			d.pass(time.Second)
		}
		d.shows("shop.test 要你登录")
		d.press("去登录")
		if len(d.Browser.Shown()) != 1 {
			t.Errorf("窗口没到前面来：%v", d.Browser.Shown())
		}
		d.press("好了")
		d.pass(time.Second)
		d.shows("你做好了")
		d.shows("登好了")
	})
}
