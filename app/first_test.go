package app_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// remedy 记下界面要它修什么。
type remedy struct {
	health.Monitor
	asked []health.Problem
}

func (r *remedy) Fix(p health.Problem) error { r.asked = append(r.asked, p); return nil }

// 出去下载或登录，回来自己再试一次，不用再点那颗按钮。只试一次。
func TestComingBackTriesAgain(t *testing.T) {
	for p, button := range map[health.Problem]string{health.Missing: "去下载", health.SignedOut: "去登录"} {
		world := fake.New(func() time.Time { return noon }, 0)
		sv := world.Services()
		r := &remedy{Monitor: sv.Health}
		sv.Health = r
		tt := ui.NewTesterWith(app.NewWindow(sv, app.Saved{}).View, theme.WindowWidth, theme.WindowHeight, ui.TesterOptions{Now: noon})
		world.SetProblem(p)
		tt.Advance(time.Second)
		if err := tt.Click(button); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			tt.SetWindowActive(false)
			tt.Advance(time.Second)
			tt.SetWindowActive(true)
			tt.Advance(time.Second)
		}
		// 头一次是出去，回来那次是再试。再试又没好，要你再点。
		if want := []health.Problem{p, p}; !slices.Equal(r.asked, want) {
			t.Errorf("%s：叫了 %q，应当是 %q", p, r.asked, want)
		}
		tt.Close()
	}
}

// 看着它做完的，「有新的」也要收走，不能只看未读数。
func TestLookingClearsDone(t *testing.T) {
	d := open(t, setup{})
	d.world.Finish(fake.Main)
	d.Advance(time.Second)
	all := d.world.Services().Whales.Whales()
	if k := all[slices.IndexFunc(all, func(k whales.Whale) bool { return k.ID == fake.Main })]; k.State != whales.Idle {
		t.Errorf("正看着它，它却还是 %s", k.State)
	}
}

// 没有地方返回的错，窗口里说出来。
func TestFaultsShow(t *testing.T) {
	world := fake.New(func() time.Time { return noon }, 0)
	sv := world.Services()
	var tell func(error)
	sv.Faults = func(fn func(error)) func() { tell = fn; return func() {} }
	tt := ui.NewTesterWith(app.NewWindow(sv, app.Saved{}).View, theme.WindowWidth, theme.WindowHeight, ui.TesterOptions{Now: noon})
	defer tt.Close()
	tell(errors.New("读不出对话"))
	tt.Advance(time.Second)
	if !tt.HasText("读不出对话") {
		t.Error("出了错，窗口里没说")
	}
}
