package app_test

import (
	"testing"
	"time"

	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/routines"
)

// weekly 是一条建议：每周一早上看一遍机票。
var weekly = routines.Spec{Title: "看一眼机票", Prompt: "查一遍三月底去东京的机票，比上周便宜了就告诉我。", Trigger: routines.Trigger{Cron: "0 9 * * 1"}}

const suggested = "要不要设成自动化：看一眼机票"

// offered 开着一头有一条建议的鲸鱼。
func offered(t *testing.T) (d *desk, status func() routines.OfferStatus) {
	t.Helper()
	d = calm(t, setup{}, fake.Tokyo)
	id := d.world.Suggest(fake.Tokyo, weekly)
	d.Advance(time.Second)
	return d, func() (out routines.OfferStatus) {
		for _, e := range d.world.Services().Conversations.Entries(fake.Tokyo, 0, 200) {
			if e.Offer != nil && e.Offer.ID == id {
				out = e.Offer.Status
			}
		}
		return out
	}
}

// 收下是打开新建的那张表，照它说的填好。表关掉什么都没设，卡片还在。存了才有，卡片收成一行。
func TestTakingASuggestionOpensTheFormFilledIn(t *testing.T) {
	d, status := offered(t)
	all := func() int { return len(d.world.Services().Routines.Routines(fake.Tokyo)) }
	waiting, had := len(d.world.Services().Pending.Items()), all()
	for _, want := range []string{suggested, weekly.Prompt, "周一 09:00"} {
		if !d.HasText(want) {
			t.Errorf("卡片上没有「%s」：%q", want, d.Texts())
		}
	}
	d.tapIn(t, suggested, "设成自动化…")
	if !d.HasText("新建自动化") || !d.HasText(weekly.Title) {
		t.Fatalf("没打开填好的表：%q", d.Texts())
	}
	d.tap(t, "取消")
	if all() != had || status() != routines.OfferOpen {
		t.Fatalf("关掉表以后有 %d 件，原来 %d 件，建议是 %q", all(), had, status())
	}
	d.tapIn(t, suggested, "设成自动化…")
	d.tap(t, "创建")
	if all() != had+1 || status() != routines.OfferTaken {
		t.Fatalf("存了以后有 %d 件，原来 %d 件，建议是 %q", all(), had, status())
	}
	if got := d.world.Services().Routines.Routines(fake.Tokyo)[had].Spec; got.Title != weekly.Title || got.Prompt != weekly.Prompt || got.Trigger != weekly.Trigger {
		t.Errorf("设成了 %+v", got)
	}
	if n := len(d.world.Services().Pending.Items()); n != waiting || !d.HasText("设成了自动化") {
		t.Errorf("「需要你的」从 %d 件变成 %d 件，窗口里是 %q", waiting, n, d.Texts())
	}
	d.tidy(t)
}

// 从填好的表里先试一次：建议算收下了，自动化先停着，看过再启用。
func TestTryingASuggestionFirst(t *testing.T) {
	d, status := offered(t)
	had := len(d.world.Services().Routines.Routines(fake.Tokyo))
	d.tapIn(t, suggested, "设成自动化…")
	d.tap(t, "先试一次，什么都不改")
	all := d.world.Services().Routines.Routines(fake.Tokyo)
	if len(all) != had+1 || !all[had].Paused || status() != routines.OfferTaken {
		t.Fatalf("有 %+v，原来 %d 件，建议是 %q", all, had, status())
	}
	if x, err := d.world.Services().Routines.Tried(all[had].ID); err != nil || x == nil || x.Status != routines.Running {
		t.Errorf("没开始试：%+v，%v", x, err)
	}
	d.tidy(t)
}

// 不用了，收成一行，什么都没设。
func TestTurningDownASuggestion(t *testing.T) {
	d, status := offered(t)
	had := len(d.world.Services().Routines.Routines(fake.Tokyo))
	d.tapIn(t, suggested, "不用了")
	if n := len(d.world.Services().Routines.Routines(fake.Tokyo)); n != had || status() != routines.OfferDeclined || !d.HasText("你说不用") {
		t.Errorf("有 %d 件，原来 %d 件，建议是 %q，窗口里是 %q", n, had, status(), d.Texts())
	}
	d.tidy(t)
}
