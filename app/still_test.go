package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// 按下去引起的布局变化，不能把按的那个东西从鼠标底下挪走。每个画面上看得见的按钮都点一遍，
// 动画的每一帧都看：点完还在的，一个像素也不许动。
func TestPressingNeverMovesWhatYouPressed(t *testing.T) {
	bare := strings.NewReplacer("收起", "", "展开", "", "显示", "")
	for _, c := range []struct {
		name  string
		saved app.Saved
		w     float32
		inbox bool
	}{
		{name: "小鲸", saved: app.Saved{Whale: fake.Main}, w: theme.WindowWidth},
		{name: "1.4 发版", saved: app.Saved{Whale: fake.Release}, w: theme.WindowWidth},
		{name: "东京之行", saved: app.Saved{Whale: fake.Tokyo}, w: theme.WindowWidth},
		{name: "每月对账", saved: app.Saved{Whale: fake.Accounts}, w: theme.WindowWidth},
		{name: "两边收着", saved: app.Saved{Whale: fake.Main, HideSidebar: true, HideInspector: true}, w: theme.WindowWidth},
		{name: "中等窗口", saved: app.Saved{Whale: fake.Main}, w: 900},
		{name: "最窄", saved: app.Saved{Whale: fake.Main}, w: theme.WindowMinWidth},
		{name: "待处理", saved: app.Saved{Whale: fake.Main}, w: theme.WindowWidth, inbox: true},
	} {
		start := func() *desk {
			d := open(t, setup{saved: c.saved, w: c.w, h: theme.WindowHeight})
			if c.inbox {
				d.press(ui.Cmd|ui.Shift, ui.KeyI)
			}
			return d
		}
		list := func(d *desk) (out []ui.AccessInfo) {
			for _, a := range d.AccessAll() {
				if (a.Role == ui.RoleButton || a.Role == ui.RoleSwitch) && abs(a.Bounds.W-a.UnclippedBounds.W)+abs(a.Bounds.H-a.UnclippedBounds.H) < 0.01 && a.Bounds.W > 0 && !under(a) {
					out = append(out, a)
				}
			}
			return out
		}
		for i, a := range list(start()) {
			d := start()
			at := center(a.Bounds)
			name := bare.Replace(a.Name)
			// same 是和它同名的有几个，离它原来的地方最近的是哪个。
			same := func() (n int, it *ui.AccessInfo) {
				for _, b := range d.AccessAll() {
					if b.Role != a.Role || bare.Replace(b.Name) != name {
						continue
					}
					n++
					if it == nil || abs(b.UnclippedBounds.Y-a.Bounds.Y)+abs(b.UnclippedBounds.X-a.Bounds.X) < abs(it.UnclippedBounds.Y-a.Bounds.Y)+abs(it.UnclippedBounds.X-a.Bounds.X) {
						it = &b
					}
				}
				return n, it
			}
			all, _ := same()
			d.PressButton(at, 0, 1)
			d.ReleaseButton(at, 0)
			seen := -1
			for range 60 {
				d.Frame()
				if d.Stats().Frames == seen { // 没有东西要画，和上一帧一样
					continue
				}
				seen = d.Stats().Frames
				n, it := same()
				if it == nil || n < all {
					break // 按完就没了，比如批准以后那张卡片收成一行
				}
				// 按下时自己会缩一点，中点不动。往下展开的，左上角不动。
				if to := center(it.UnclippedBounds); !near(to, at) && abs(it.UnclippedBounds.X-a.Bounds.X)+abs(it.UnclippedBounds.Y-a.Bounds.Y) > 0.01 {
					t.Errorf("%s：点第 %d 个「%s」，它从 %v 挪到了 %v", c.name, i, a.Name, a.Bounds, it.UnclippedBounds)
					break
				}
			}
			d.Close()
		}
	}
}

func center(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2} }

func near(a, b ui.Point) bool { return abs(a.X-b.X) < 0.01 && abs(a.Y-b.Y) < 0.01 }

func abs(v float32) float32 { return max(v, -v) }

// under 报告一样东西滚到了工具栏底下，点它点到的是工具栏。
func under(a ui.AccessInfo) bool { return a.Bounds.Y < theme.BarHeight && a.Bounds.H > theme.Tool }

// drafted 是一张写好的技能草稿，怎么做那一格换成 body。
func drafted(t *testing.T, o setup, body string) *desk {
	t.Helper()
	d := open(t, o)
	d.command(t, "learn")
	d.Advance(time.Second)
	d.tap(t, locales.DraftWrite())
	d.step(80)
	d.Advance(time.Second)
	d.tap(t, locales.CommonEdit())
	for range 20 {
		if a, ok := d.focused(); ok && strings.HasPrefix(a.Value, "1. ") {
			break
		}
		d.press(0, ui.KeyTab)
	}
	d.press(ui.Cmd, ui.KeyA)
	d.Type(body)
	d.press(ui.Cmd, ui.KeyEnter)
	d.Advance(time.Second)
	return d
}

// 技能草稿的做法放不下，先露几行，头上一行和别处就地展开的一样：箭头在左，读屏听得到收着还是开着，点完它还在鼠标底下，再点收回去。
// 放不放得下照真的高度算：两行英文字数再多，也没有东西可以展开。
func TestTheStepsOfADraftOpenInPlace(t *testing.T) {
	long := strings.Repeat("1. 先列要点，每一点配一个数字，数字都来自原始资料。\n", 12)
	for lang, short := range map[string]string{"zh-CN": "1. 先列要点。", "en": strings.Repeat("Read the notes and write it down. ", 6)} {
		d := drafted(t, setup{lang: lang}, long)
		card := func() ui.Rect {
			for _, a := range d.AccessAll() {
				if a.Role == ui.RoleGroup && strings.HasPrefix(a.Name, locales.DraftLabel("")) {
					return a.UnclippedBounds
				}
			}
			t.Fatalf("没有草稿的卡片：%q", d.Texts())
			return ui.Rect{}
		}
		head := func() ui.AccessInfo {
			a, ok := d.AccessByRole(ui.RoleButton, locales.DraftHow())
			if !ok {
				t.Fatalf("%s：没有「%s」那一行：%q", lang, locales.DraftHow(), d.Texts())
			}
			return a
		}
		was, shut := card(), head()
		d.shoot(t, "draft-long-shut-"+lang)
		d.ClickAt(center(shut.Bounds))
		d.Advance(time.Second)
		if now := head(); shut.Expanded || !now.Expanded || !near(center(now.Bounds), center(shut.Bounds)) {
			t.Errorf("%s：展开前 %v 在 %v，展开后 %v 在 %v", lang, shut.Expanded, shut.Bounds, now.Expanded, now.Bounds)
		}
		if now := card(); now.H < was.H+50 {
			t.Errorf("%s：展开以后卡片从 %v 高到 %v", lang, was.H, now.H)
		}
		d.shoot(t, "draft-long-open-"+lang)
		d.ClickAt(center(head().Bounds))
		d.Advance(time.Second)
		if now := card(); now.H != was.H || head().Expanded {
			t.Errorf("%s：收起来以后卡片 %v 高，原来 %v", lang, now.H, was.H)
		}
		d.tidy(t)

		d = drafted(t, setup{lang: lang}, short)
		if _, ok := d.AccessByRole(ui.RoleButton, locales.DraftHow()); ok {
			t.Errorf("%s：都看得见了还能展开", lang)
		}
		d.shoot(t, "draft-short-"+lang)
	}
}
