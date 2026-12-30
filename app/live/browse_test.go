package live_test

import (
	"bytes"
	"image"
	"image/jpeg"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/connector/browsertest"
	"github.com/liustack/mywhale/engine/enginetest"
)

// 从一头鲸鱼碰到登录页，到你在窗口里登好、它接着做。
func TestSigningInFromTheWindow(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		d.Browser.Put("https://shop.test/account", browsertest.Site{Title: "Shop", Controls: []browsertest.Control{
			{Ref: "e4", Is: "textbox", Tag: "input", Attrs: map[string]string{"type": "password"}, Words: "Password"}}})
		d.must(d.sv.Connectors.SetBrowser(true))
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
			r.must(r.sv.Connectors.SetBrowser(true))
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

// 鲸鱼在用浏览器：左栏写在哪个网站，右栏说得出这一步、看得到网页，你接过来就看不到了。做完了左栏不再写。
func TestWatchingAWhaleInItsBrowser(t *testing.T) {
	window(t, func(d *desk) {
		const shop = "https://shop.test/tea"
		var shot bytes.Buffer
		d.must(jpeg.Encode(&shot, image.NewGray(image.Rect(0, 0, 40, 20)), nil))
		id := d.main()
		d.Browser.Put(shop, browsertest.Site{Title: "Shop", Shot: shot.Bytes(), Controls: []browsertest.Control{{Ref: "e7", Is: "button", Tag: "button", Words: "Order\nnow"}}})
		d.must(d.sv.Connectors.SetBrowser(true))
		d.pass(3 * time.Second)
		d.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Theirs("browser", "browser_navigate", `{"url":"`+shop+`"}`)
			turn.Pause(20 * time.Second)
			turn.Theirs("browser", "browser_click", `{"target":"e7"}`)
			turn.Say("买好了")
		})
		line := func() string {
			for _, k := range d.sv.Whales.Whales() {
				if k.ID == id {
					return k.Line()
				}
			}
			return ""
		}
		d.say("买茶")
		d.pass(2 * time.Second)
		if got := line(); got != "正在浏览 shop.test" {
			t.Errorf("左栏写着「%s」", got)
		}
		d.shows("打开了网页")
		d.pass(time.Second)
		if len(d.Browser.Seen()) == 0 {
			t.Error("没去拍网页")
		}
		if img, err := d.sv.Browsers.View(id); err != nil || img == nil || img.Bounds().Dx() != 40 {
			t.Errorf("画面是 %v，%v", img, err)
		}
		d.pass(20 * time.Second)
		d.shows("正要点「Order now」")
		d.must(d.sv.Browsers.Take(id))
		d.pass(time.Second)
		d.shows("你在用，它在等。")
		d.Browser.Seen()
		d.pass(20 * time.Second)
		if took := d.Browser.Seen(); len(took) != 0 {
			t.Errorf("在你手上还在拍：%q", took)
		}
		if got := line(); got == "正在浏览 shop.test" {
			t.Error("在你手上，左栏还写着它在浏览")
		}
		d.must(d.sv.Browsers.GiveBack(id))
		d.must(d.sv.Desk.Deny(d.sv.Pending.Items()[0].Request.ID))
		d.pass(2 * time.Second)
		if got := line(); got != "买好了" {
			t.Errorf("做完了左栏写着「%s」", got)
		}
	})
}

// 鲸鱼要用浏览器，你把它关了：和日历走同一条路，一张卡片，什么都没替你打开。
func TestAskingForTheBrowserShowsTheWay(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.must(r.sv.Connectors.SetBrowser(false))
		r.Sleep(3 * time.Second)
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("connector_offer", map[string]any{"which": "browser"})
			t.Say("浏览器还关着，上面那张卡片带你去打开。")
		})
		r.send(id, "你能操作浏览器么，操作给我看看")
		var cards []string
		for _, e := range r.sv.Conversations.Entries(id, 0, 100) {
			if e.Connect != "" {
				cards = append(cards, e.Connect+"："+e.Text)
			}
		}
		if !slices.Equal(cards, []string{connectors.BrowserName + "：用不了浏览器，去连接器里看看。"}) || r.sv.Connectors.Browser(id).On {
			t.Errorf("卡片是 %q，开着 %v", cards, r.sv.Connectors.Browser(id).On)
		}
	})
}
