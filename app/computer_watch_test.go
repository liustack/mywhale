package app_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// 一头鲸鱼在用电脑，胶囊写着在哪个应用里。点一下，右栏露出这一步和它看到的画面，用完了那一组自己收走。
func TestTheCapsuleSaysWhichAppAWhaleIsIn(t *testing.T) {
	d := calm(t, setup{still: true, saved: app.Saved{HideInspector: true}}, fake.Tokyo)
	d.world.Hands(computer.At{Whale: fake.Tokyo}, nil)
	d.Advance(time.Second)
	if !d.HasText("正在用电脑") {
		t.Errorf("还没进应用，没写它在用电脑：%q", d.Texts())
	}
	d.world.Hands(computer.At{Whale: fake.Tokyo, App: "备忘录", Doing: computer.Typing}, nil)
	d.Advance(time.Second)
	if !d.HasText("正在操作「备忘录」") {
		t.Fatalf("胶囊没写在哪个应用里：%q", d.Texts())
	}
	d.ClickAt(d.capsule(t).Center())
	d.Advance(time.Second)
	if !d.HasText("正在打字") || !d.HasText("备忘录") {
		t.Fatalf("点了胶囊，右栏没说它在做什么：%q", d.Texts())
	}
	pictured := func() bool { _, ok := d.AccessByRole(ui.RoleImage, "「备忘录」现在的画面"); return ok }
	if pictured() {
		t.Error("还没有画面，却画了一张")
	}
	d.world.Hands(computer.At{Whale: fake.Tokyo, App: "备忘录", Doing: computer.Reading, Picture: 1}, notes())
	d.until(t, "它看到的画面", pictured)
	if !d.HasText("正在看") {
		t.Errorf("没写它在看：%q", d.Texts())
	}
	// 换到别的应用，旧的画面不留着。
	d.world.Hands(computer.At{Whale: fake.Tokyo, App: "Pages", Doing: computer.Clicking}, nil)
	d.Advance(time.Second)
	if _, ok := d.AccessByRole(ui.RoleImage, "「Pages」现在的画面"); ok || !d.HasText("正在操作「Pages」") {
		t.Errorf("换了应用以后是 %q", d.Texts())
	}
	// 用的是你的鼠标和键盘，胶囊和右栏都说出来，不用了就不说。
	d.world.Hands(computer.At{Whale: fake.Tokyo, App: "Pages", Doing: computer.Clicking, Pointer: true}, nil)
	d.Advance(time.Second)
	if !d.HasText("正用你的鼠标操作「Pages」") || !d.HasText("正在用你的鼠标和键盘") {
		t.Errorf("没说用的是你的鼠标：%q", d.Texts())
	}
	d.world.Hands(computer.At{Whale: fake.Tokyo, App: "Pages", Doing: computer.Clicking}, nil)
	d.Advance(time.Second)
	if !d.HasText("正在操作「Pages」") || !d.HasText("正在点击") {
		t.Errorf("回到后台做以后是 %q", d.Texts())
	}
	d.world.Hands(computer.At{}, nil)
	d.Advance(time.Second)
	if d.HasText("正在操作「Pages」") || d.HasText("正在点击") {
		t.Errorf("用完了还写着：%q", d.Texts())
	}
	d.tidy(t)
}

// 等你定的事在前面：胶囊先写那件，点了去那件。
func TestWhatWaitsForYouComesBeforeTheComputer(t *testing.T) {
	d := open(t, setup{still: true, saved: app.Saved{Whale: fake.Main}})
	d.world.Hands(computer.At{Whale: fake.Main, App: "备忘录"}, nil)
	d.Advance(time.Second)
	if d.win.Roster.Need(fake.Main) == "" {
		t.Fatal("这头没有等你的事")
	}
	if d.HasText("正在操作「备忘录」") {
		t.Error("等你定的事让在用电脑盖住了")
	}
}

// TestTourComputerWatch 把用电脑时的几种样子各拍一张，给人看，不比对。
func TestTourComputerWatch(t *testing.T) {
	if shots() == "" {
		t.Skip("要看图才跑")
	}
	for _, dark := range []bool{false, true} {
		tag := map[bool]string{false: "-light", true: "-dark"}[dark]
		d := calm(t, setup{still: true, dark: dark, w: theme.WindowWidth, h: theme.WindowHeight}, fake.Tokyo)
		d.world.Hands(computer.At{Whale: fake.Tokyo}, nil)
		d.Advance(time.Second)
		d.shoot(t, "using-before-an-app"+tag)
		d.world.Hands(computer.At{Whale: fake.Tokyo, App: "备忘录", Doing: computer.Typing, Picture: 1}, notes())
		for range 20 {
			d.Advance(50 * time.Millisecond)
			time.Sleep(time.Millisecond)
		}
		d.shoot(t, "using-an-app"+tag)
		d.world.Hands(computer.At{Whale: fake.Tokyo, App: "备忘录", Doing: computer.Clicking, Pointer: true}, nil)
		d.Advance(time.Second)
		d.shoot(t, "using-the-mouse"+tag)
		d.world.Hands(computer.At{Whale: fake.Tokyo, App: "备忘录", Doing: computer.Clicking}, nil)
		d.world.Wonders(fake.Tokyo, approvals.Question{
			Ask: locales.ComputerMouseAsk(), Closed: true,
			Notes:   []string{locales.ComputerMouseIn("备忘录"), locales.ComputerMouseSays("后台点不到「共享」，菜单打不开"), locales.ComputerMouseWarn()},
			Options: []approvals.Option{{Title: locales.ComputerMouseYes(), Detail: locales.ComputerMouseYesMore()}, {Title: locales.ComputerDeny()}},
		})
		d.Advance(time.Second)
		d.shoot(t, "mouse-card"+tag)

		for name, set := range map[string]func(*computer.Use){
			"off":       func(u *computer.Use) { u.On = false },
			"left-out":  func(u *computer.Use) { u.On, u.Except = true, []int64{fake.Tokyo} },
			"barred":    func(u *computer.Use) { u.On, u.Control = true, computer.None },
			"not-known": func(u *computer.Use) { u.On, u.Control, u.Screen = true, computer.All, computer.Unknown },
			"ready":     func(u *computer.Use) { u.On, u.Control, u.Screen = true, computer.All, computer.All },
		} {
			d := calm(t, setup{still: true, dark: dark}, fake.Tokyo)
			d.world.Operate(set)
			d.world.Offer(fake.Tokyo, computer.Name)
			d.Advance(time.Second)
			d.shoot(t, "card-"+name+tag)
		}
	}
}
