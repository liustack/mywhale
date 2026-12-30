package app_test

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
)

// said 报告一头鲸鱼的对话里有没有你说的这一句。
func (d *desk) said(whale int64, text string) bool {
	return slices.ContainsFunc(d.world.Services().Conversations.Entries(whale, 0, 500), func(e chat.Entry) bool {
		return e.Kind == chat.User && e.Text == text
	})
}

// 小鲸的对话底下，每个有事的目标一张卡片，收着只有一行。别的鲸鱼的对话里没有。
// 展开了要你定的就地定，和「需要你的」里是同一件：定了两处都收走。
func TestLittleWhaleSumsUpTheGoals(t *testing.T) {
	d := calm(t, setup{}, fake.Main)
	waits := locales.DigestOneWaits("把 1.4 的公告放上官网")
	done := locales.DigestOneDone("把这周说错的句子整理成一本")
	for _, name := range []string{waits, done} {
		if _, ok := d.starts(name); !ok {
			t.Fatalf("小鲸底下没有「%s」：%q", name, d.Texts())
		}
	}
	if _, ok := d.starts(locales.ApprovalApprove()); ok {
		t.Error("收着的卡片上就有批准")
	}
	before := len(d.world.Services().Pending.Items())
	d.tap(t, waits)
	d.tap(t, locales.ApprovalApprove())
	if _, ok := d.starts(waits); ok {
		t.Error("批准了，卡片还在")
	}
	if n := len(d.world.Services().Pending.Items()); n != before-1 {
		t.Errorf("「需要你的」里还有 %d 件，批准前 %d 件", n, before)
	}

	d.win.Go(fake.Tokyo)
	d.Advance(time.Second)
	if _, ok := d.starts(done); ok {
		t.Error("东京之行的对话底下也有汇总的卡片")
	}
}

// 卡片上回一句，直接交给那个目标的鲸鱼，不进小鲸的对话。「知道了」把有结果了的收走。
func TestACardSpeaksToItsGoal(t *testing.T) {
	d := calm(t, setup{}, fake.Main)
	done := locales.DigestOneDone("把这周说错的句子整理成一本")
	d.tap(t, done)
	d.tap(t, kit.Named(locales.ChatHint, "练口语"))
	d.Type("再加一类：时态")
	d.Key(0, ui.KeyEnter)
	d.Advance(time.Second)
	if !d.said(fake.Practice, "再加一类：时态") {
		t.Error("练口语没收到")
	}
	if d.said(fake.Main, "再加一类：时态") {
		t.Error("进了小鲸的对话")
	}
	d.tap(t, locales.DigestSeen())
	d.Advance(time.Second)
	if _, ok := d.starts(done); ok {
		t.Error("知道了，卡片还在")
	}
	if d.win.Now().Whale != fake.Main {
		t.Errorf("离开了小鲸，到了 %d", d.win.Now().Whale)
	}
}
