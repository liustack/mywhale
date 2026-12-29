package app_test

import (
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/app/whales"
)

const awayLine = "你不在时"

// missed 停在小鲸，东京那头出了几件事。
func missed(t testing.TB, o setup) (*desk, whales.Missed) {
	t.Helper()
	d := calm(t, o, fake.Main)
	m := d.world.Miss(fake.Tokyo)
	d.Advance(time.Second)
	return d, m
}

// 回到一个目标，你离开的那一处有一行，数是分开的。离开再回来就没了。
func TestComingBackShowsWhatWasMissed(t *testing.T) {
	d, _ := missed(t, setup{})
	if d.HasText(awayLine) {
		t.Fatal("别的目标的事写到这里来了")
	}
	d.win.Go(fake.Tokyo)
	d.Advance(time.Second)
	for _, want := range []string{awayLine, "2 条支线有结果了", "自动化跑了 1 次", "1 件没做成", "1 件等你定"} {
		if !d.HasText(want) {
			t.Errorf("没有「%s」：%q", want, d.Texts())
		}
	}
	var lines []string
	for _, x := range d.Texts() {
		if x == awayLine || x == "「比三家酒店」做完了，已核对：浅草那家最便宜" {
			lines = append(lines, x)
		}
	}
	if len(lines) < 2 || lines[0] != awayLine || lines[len(lines)-1] == awayLine {
		t.Errorf("那一行不在你离开的地方：%q", lines)
	}
	d.win.Go(fake.Main)
	d.Advance(time.Second)
	d.win.Go(fake.Tokyo)
	d.Advance(time.Second)
	if d.HasText(awayLine) {
		t.Errorf("看过了还在：%q", d.Texts())
	}
	d.tidy(t)
}

// 看着的时候出的事，不说是你不在时。窗口退到后面再回来就说。
func TestMissedIsOnlyWhatHappenedElsewhere(t *testing.T) {
	d := calm(t, setup{}, fake.Tokyo)
	d.world.Miss(fake.Tokyo)
	d.Advance(time.Second)
	if d.HasText(awayLine) {
		t.Fatalf("就在眼前的也说成不在时：%q", d.Texts())
	}
	d.SetWindowActive(false)
	d.world.Miss(fake.Tokyo)
	d.Advance(time.Second)
	if d.HasText(awayLine) {
		t.Fatalf("还没回来就写了：%q", d.Texts())
	}
	d.SetWindowActive(true)
	d.Advance(time.Second)
	if !d.HasText(awayLine) {
		t.Errorf("回来了没有那一行：%q", d.Texts())
	}
	d.tidy(t)
}

// 每个数带你去头一件那里。定了的就不再数，都没了那一行也没了。
func TestMissedCountsLeadThere(t *testing.T) {
	d, m := missed(t, setup{})
	d.win.Go(fake.Tokyo)
	d.Advance(time.Second)
	d.tap(t, "1 件等你定")
	if !d.HasText("运行一条命令") {
		t.Errorf("没去到要定的那件：%q", d.Texts())
	}
	if err := d.world.Services().Desk.Deny(m.Waiting[0]); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if d.HasText("1 件等你定") || slices.ContainsFunc(d.world.Services().Pending.Items(), func(i pending.Item) bool { return i.ID == m.Waiting[0] }) {
		t.Errorf("定了还写着等你定：%q", d.Texts())
	}
	d.tidy(t)
}

// 从通知、「需要你的」点过来的，停在那一件上，不被那一行带走。
func TestMissedDoesNotTakeYouElsewhere(t *testing.T) {
	d, m := missed(t, setup{w: 1280, h: 480})
	d.win.Visit(fake.Tokyo, m.Failed.First, 0)
	d.Advance(time.Second)
	if !d.HasText("「订餐厅」没做成：网站要手机验证码") {
		t.Errorf("没停在点过来的那一件：%q", d.Texts())
	}
	d.tidy(t)
}
