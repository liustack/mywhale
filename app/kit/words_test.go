package kit_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
)

var now = time.Date(2026, 12, 25, 10, 24, 0, 0, time.UTC) // 周五

// says 在两种语言里各问一遍。
func says(t *testing.T, what string, ask func() string, en, zh string) {
	t.Helper()
	for tag, want := range map[string]string{"en": en, "zh-Hans": zh} {
		apptest.In(t, tag)
		if got := ask(); got != want {
			t.Errorf("%s，%s：是 %q，应当是 %q", tag, what, got, want)
		}
	}
}

func TestDaysAndClocksReadLikeTheLanguage(t *testing.T) {
	ago := func(d int, hour int) time.Time { return time.Date(2026, 12, 25-d, hour, 5, 0, 0, time.UTC) }
	for _, c := range []struct {
		what   string
		at     time.Time
		en, zh string
	}{
		{"今天", ago(0, 9), "Today", "今天"},
		{"昨天", ago(1, 23), "Yesterday", "昨天"},
		{"明天", ago(-1, 1), "Tomorrow", "明天"},
		{"两天前", ago(2, 9), "Wed", "周三"},
		{"三天后", ago(-3, 9), "Mon", "周一"},
		{"上个月", time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC), "Nov 3", "11 月 3 日"},
		{"去年", time.Date(2025, 11, 3, 9, 0, 0, 0, time.UTC), "Nov 3, 2025", "2025 年 11 月 3 日"},
	} {
		says(t, c.what, func() string { return kit.Day(c.at, now) }, c.en, c.zh)
	}
	says(t, "钟点", func() string { return kit.Clock(ago(0, 15)) }, "3:05 PM", "15:05")
	says(t, "列表里的今天", func() string { return kit.When(ago(0, 9), now) }, "9:05 AM", "09:05")
	says(t, "列表里的昨天", func() string { return kit.When(ago(1, 9), now) }, "Yesterday", "昨天")
	says(t, "哪天几点", func() string { return kit.DayTime(ago(1, 9), now) }, "Yesterday 9:05 AM", "昨天 09:05")
	if got := kit.When(time.Time{}, now); got != "" {
		t.Errorf("没有时间的写成了 %q", got)
	}
}

// 用户在系统里选了 24 小时制，或者按别的地方写日期，英文界面也照他的来。
func TestDatesFollowTheUsersRegion(t *testing.T) {
	was := kit.Region
	t.Cleanup(func() { kit.Region = was })
	kit.Region = func() i18n.Region { return i18n.RegionFor("en-GB") }
	apptest.In(t, "en")
	at := time.Date(2026, 11, 3, 15, 5, 0, 0, time.UTC)
	if got := kit.Day(at, now) + "，" + kit.Clock(at); got != "3 Nov，15:05" {
		t.Errorf("英国的写法是 %q", got)
	}
}

func TestLengthsOfTime(t *testing.T) {
	for _, c := range []struct {
		d      time.Duration
		en, zh string
	}{
		{200 * time.Millisecond, "Under 1 sec", "不到 1 秒"},
		{time.Second, "1 sec", "1 秒"},
		{3 * time.Minute, "3 min", "3 分钟"},
		{time.Hour, "1 hr", "1 小时"},
		{2*time.Hour + 5*time.Minute, "2 hr 5 min", "2 小时 5 分钟"},
	} {
		says(t, c.d.String(), func() string { return kit.Span(c.d) }, c.en, c.zh)
	}
}

// 中文按万说，英文按千和百万说。
func TestAmountsCountTheWayTheLanguageDoes(t *testing.T) {
	for _, c := range []struct {
		n      int64
		en, zh string
	}{
		{0, "0 tokens", "0 token"},
		{812, "812 tokens", "812 token"},
		{9_999, "10K tokens", "9999 token"},
		{12_345, "12.3K tokens", "1.2 万 token"},
		{1_200_000, "1.2M tokens", "120 万 token"},
		{20_000_000, "20M tokens", "2000 万 token"},
	} {
		says(t, "token", func() string { return kit.Tokens(c.n) }, c.en, c.zh)
	}
	says(t, "不带单位", func() string { return kit.Amount(1_200_000) }, "1.2M", "120 万")
	says(t, "占几成", func() string { return kit.Percent(0.42) }, "42%", "42%")
	says(t, "字节", func() string { return kit.Bytes(1) }, "1 byte", "1 字节")
	says(t, "几十 KB", func() string { return kit.Bytes(34 << 10) }, "34 KB", "34 KB")
	says(t, "几 MB", func() string { return kit.Bytes(5 << 19) }, "2.5 MB", "2.5 MB")
	says(t, "快到上限", func() string { return kit.Used(92, 100) }, "90% of the limit used", "用了上限的九成")
}

func TestJoinedNames(t *testing.T) {
	says(t, "几样东西", func() string { return kit.List("a.md", "b.md", "c.md") }, "a.md, b.md, c.md", "a.md、b.md、c.md")
	says(t, "读屏念的一行", func() string { return kit.Say("Blue", "", "3") }, "Blue, 3", "Blue，3")
	says(t, "什么都没有", func() string { return kit.List() + kit.Say() }, "", "")
}

// 名字挨着汉字的那一头是字母或数字，就空一格。名字里面照你起的样子，英文的句子本来就空着。
func TestANameInASentence(t *testing.T) {
	for _, c := range []struct{ name, en, zh string }{
		{"小鲸", "Message 小鲸", "跟小鲸说"},
		{"1.4 发版", "Message 1.4 发版", "跟 1.4 发版说"},
		{"Podcast", "Message Podcast", "跟 Podcast 说"},
		{"学Go", "Message 学Go", "跟学Go 说"},
		{"「账」", "Message 「账」", "跟「账」说"},
		{"", "Message ", "跟说"},
	} {
		says(t, c.name, func() string { return kit.Named(locales.ChatHint, c.name) }, c.en, c.zh)
	}
	says(t, "提到两回", func() string { return kit.Named(locales.FoldersThroughOne, "Podcast") },
		"Added when you gave it to Podcast. Deleting Podcast removes it too.", "是交给 Podcast 时加的，删掉 Podcast 就一起移除")
	busy := func(name string) string { return locales.BusyTask(name, "x") }
	says(t, "在句子开头", func() string { return kit.Named(busy, "Podcast") }, "Podcast is working on “x”", "Podcast 正在做「x」")
}
