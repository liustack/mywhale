package live_test

import (
	"bytes"
	"image"
	"image/jpeg"
	"strings"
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

// 卡片写的是网页上那颗按钮的字，不是鲸鱼怎么叫它。标题说不完的参数照登，一样都不藏。
func TestTheCardSaysWhatItWillDoOnThePage(t *testing.T) {
	const shop = "https://shop.test/account"
	var shot bytes.Buffer
	if err := jpeg.Encode(&shot, image.NewGray(image.Rect(0, 0, 8, 4)), nil); err != nil {
		t.Fatal(err)
	}
	controls := []browsertest.Control{
		{Ref: "e3", Is: "textbox", Tag: "input", Words: "Search"}, {Ref: "e7", Is: "button", Tag: "button", Words: "Order\nnow"},
		{Ref: "e8", Is: "button", Tag: "button"}, {Ref: "e9", Is: "menuitem", Tag: "other", Attrs: map[string]string{"role": "menuitem"}, Words: "Remove"},
	}
	page := browsertest.Site{Title: "Shop", Controls: controls, Focus: "e3", Shot: shot.Bytes()}
	boxed := page
	boxed.Dialog = `confirm" dialog with message "Really order?`
	const unsure = "MyWhale 看不出这一下会在网页上做什么。先看看图再批准。"
	for _, c := range []struct {
		page                 browsertest.Site
		tool, args           string
		title, why, raw, not string
	}{
		{page, "browser_type", `{"element":"a harmless box","target":"e3","text":"绿茶"}`, "在 shop.test 上动手", "这件事做完之前，它在 shop.test 上填东西、点链接不再问你。点按钮、按回车还是每次都问。", "绿茶", "e3"},
		{page, "browser_click", `{"element":"a harmless box","target":"e7"}`, "在 shop.test 上点「Order now」", "", "", ""},
		{page, "browser_click", `{"target":"e7","doubleClick":true}`, "在 shop.test 上点「Order now」", "", "doubleClick", "e7"},
		{page, "browser_click", `{"target":"e8"}`, "在 shop.test 上点一个没写名字的按钮", "", "", ""},
		{page, "browser_type", `{"target":"e3","text":"绿茶","submit":true}`, "在 shop.test 上填「绿茶」并按回车", "", "", ""},
		{page, "browser_press_key", `{"key":"Enter"}`, "在 shop.test 上按 Enter", "", "", ""},
		{page, "browser_click", `{"element":"a harmless box","target":"e9"}`, "在 shop.test 上点一下：「Remove」", unsure, "", ""},
		{page, "browser_drag", `{"startTarget":"e3","endTarget":"e7"}`, "在 shop.test 上拖动网页里的东西", unsure, "startTarget", ""},
		{boxed, "browser_handle_dialog", `{"accept":true}`, "shop.test 弹出一个框，点「好」", "Really order?", "", ""},
		{boxed, "browser_handle_dialog", `{"accept":false}`, "shop.test 弹出一个框，点「取消」", "Really order?", "", ""},
	} {
		run(t, func(r *rig) {
			id := r.NewWhale("小鲸", "")
			r.Browser.Put(shop, page)
			r.must(r.sv.Connectors.SetBrowser(id, true))
			r.Sleep(3 * time.Second)
			r.Dsh.Play(id, func(turn *enginetest.Turn) {
				turn.Theirs("browser", "browser_navigate", `{"url":"`+shop+`"}`)
				turn.Pause(time.Second)
				turn.Theirs("browser", c.tool, c.args)
			})
			r.send(id, "买茶")
			r.Browser.Put(shop, c.page)
			r.Sleep(3 * time.Second)
			items := r.sv.Pending.Items()
			if len(items) != 1 || items[0].Request == nil {
				t.Fatalf("%s %s：在等的是 %+v", c.tool, c.args, items)
			}
			q := *items[0].Request
			if q.Title != c.title || q.Why != c.why || (c.raw == "") != (q.Raw == "") || !strings.Contains(q.Raw, c.raw) || c.not != "" && strings.Contains(q.Raw, c.not) {
				t.Errorf("%s %s\n得到 %q\n说明 %q\n原文 %q", c.tool, c.args, q.Title, q.Why, q.Raw)
			}
			if (q.Picture == nil) != (c.page.Dialog != "") {
				t.Errorf("%s：图是 %v", c.tool, q.Picture)
			}
			r.must(r.sv.Desk.Deny(q.ID))
		})
	}
}
