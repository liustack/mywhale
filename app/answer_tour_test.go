package app_test

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
)

// TestTourAnswerComesBack 拍转发出去的事回到说话的地方：小鲸那里的回复卡，东京之行那里转发来的那一行，
// 「需要你的」，点一头鲸鱼的头像弹出的概览。两种语言，深浅两色。给人看，不比对。
func TestTourAnswerComesBack(t *testing.T) {
	if os.Getenv("MYWHALE_SHOTS") == "" {
		t.Skip("要看图才跑")
	}
	for _, lang := range []string{"zh-Hans", "en"} {
		for _, dark := range []bool{false, true} {
			tag := "-" + lang + map[bool]string{false: "-light", true: "-dark"}[dark]
			t.Run(tag[1:], func(t *testing.T) {
				apptest.In(t, lang)
				for name, make := range map[string]func(now func() time.Time, history int) *fake.World{"calm": fake.Calm, "busy": fake.New} {
					d := open(t, setup{still: true, dark: dark, lang: lang, world: make(func() time.Time { return noon }, 0)})
					d.win.Visit(fake.Main, forwardIn(t, d, fake.Main), 0)
					d.Advance(time.Second)
					d.shoot(t, name+"-main"+tag)
					d.peekAt(t, fake.Tokyo)
					d.shoot(t, name+"-peek"+tag)
					d.Key(0, ui.KeyEscape)
					d.Advance(time.Second)
					d.win.Visit(fake.Tokyo, forwardIn(t, d, fake.Tokyo), 0)
					d.Advance(time.Second)
					d.shoot(t, name+"-tokyo"+tag)
					d.press(ui.Cmd|ui.Shift, ui.KeyI)
					d.Advance(time.Second)
					d.shoot(t, name+"-tray"+tag)
				}
			})
		}
	}
}

// forwardIn 是一头鲸鱼对话里转发、转交的那一行。
func forwardIn(t *testing.T, d *desk, whale int64) int64 {
	t.Helper()
	for _, e := range d.world.Services().Conversations.Entries(whale, 0, 500) {
		if e.Kind == chat.Handoff {
			return e.ID
		}
	}
	t.Fatalf("鲸鱼 %d 的对话里没有转发的那一行", whale)
	return 0
}

// peekAt 点对话里那头鲸鱼的头像。还没有概览的时候什么都不做。
func (d *desk) peekAt(t *testing.T, whale int64) {
	t.Helper()
	name := d.win.Roster.Peek(whale).Name
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == peekLabel(name) {
			d.ClickAt(center(a.Bounds))
			d.Advance(time.Second)
			return
		}
	}
}

func peekLabel(name string) string { return kit.Named(locales.PeekLabel, name) }
