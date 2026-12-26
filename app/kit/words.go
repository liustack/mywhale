package kit

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/i18n"
	"github.com/liustack/mywhale/locales"
)

// 时间、数量和几样东西连着说，全应用只在这里写。放进一句话之前先在这里写好，
// 再当成一段字交给目录里的那一句，别的地方不自己拼。

// Region 是用户在系统里选的日期和时间的写法，真窗口里是 mygo.App.Region。
// 没人给就照语言最常用的那个地方。开窗之前定下，后面不再换。
var Region = func() i18n.Region { return i18n.RegionFor(i18n.Locale()) }

func date(t time.Time, skeleton string) string {
	return spaced(i18n.FormatDate(Region().FormatLocale(i18n.Locale()), t, i18n.DateOptions{Skeleton: skeleton}))
}

// spaced 照我们中文的排法，在汉字和数字之间空一格。系统的数据写成「12月25日」「120万」，
// 和句子里别的数字（「3 分钟」）就不是一个样子了。
func spaced(s string) string {
	var out strings.Builder
	var last rune
	for _, r := range s {
		if unicode.IsDigit(last) && unicode.Is(unicode.Han, r) || unicode.Is(unicode.Han, last) && unicode.IsDigit(r) {
			out.WriteByte(' ')
		}
		out.WriteRune(r)
		last = r
	}
	return out.String()
}

// slot 在句子里替名字占个位置，谁的名字里都不会有它。
const slot = '\uE000'

// Named 把名字放进一句话。挨着汉字的那一头是字母或数字，就空一格：「跟 1.4 发版说」。
// 名字里面不动，那是你起的。
func Named(say func(name string) string, name string) string {
	tight := func(han, r rune) bool {
		return unicode.Is(unicode.Han, han) && r < unicode.MaxLatin1 && (unicode.IsLetter(r) || unicode.IsDigit(r))
	}
	first, _ := utf8.DecodeRuneInString(name)
	last, _ := utf8.DecodeLastRuneInString(name)
	var out strings.Builder
	parts := strings.Split(say(string(slot)), string(slot)) // 一句里可能提到两回
	for i, part := range parts {
		if i > 0 {
			out.WriteString(name)
			if next, _ := utf8.DecodeRuneInString(part); tight(next, last) {
				out.WriteByte(' ')
			}
		}
		out.WriteString(part)
		if end, _ := utf8.DecodeLastRuneInString(part); i < len(parts)-1 && tight(end, first) {
			out.WriteByte(' ')
		}
	}
	return out.String()
}

// Clock 是几点几分，12 还是 24 小时照用户的系统。
func Clock(t time.Time) string { return date(t, "jm") }

func days(a, b time.Time) int {
	y, m, d := a.Date()
	y2, m2, d2 := b.Date()
	return int(time.Date(y2, m2, d2, 12, 0, 0, 0, time.UTC).Sub(time.Date(y, m, d, 12, 0, 0, 0, time.UTC)).Hours() / 24)
}

// Today 报告 t 是不是今天。
func Today(t, now time.Time) bool { return days(t, now) == 0 }

// Day 是哪一天：今天、昨天、周几、几月几日。
func Day(t, now time.Time) string {
	switch d := days(t, now); {
	case d == 0:
		return locales.DayToday()
	case d == 1:
		return locales.DayYesterday()
	case d == -1:
		return locales.DayTomorrow()
	case d > 1 && d < 7, d < 0 && d > -7:
		return date(t, "EEE")
	}
	if t.Year() == now.Year() {
		return date(t, "MMMd")
	}
	return date(t, "yMMMd")
}

// Date 是带年份的日期，写一个定下来、可能隔很久的日子用。
func Date(t time.Time) string { return date(t, "yMMMd") }

// DayCase 是一句话里提到哪一天时挑哪种说法，文案目录里照它分开写整句：today、yesterday、tomorrow 和 other。
// other 的那一句再用 Day 给的日子。日子的词直接塞进句子中间，英文会冒出一个大写的 Today。
func DayCase(t, now time.Time) string {
	switch days(t, now) {
	case 0:
		return "today"
	case 1:
		return "yesterday"
	case -1:
		return "tomorrow"
	}
	return "other"
}

// DayTime 是哪一天的几点。
func DayTime(t, now time.Time) string { return locales.DayAt(Day(t, now), Clock(t)) }

// When 给列表用：今天写钟点，别的日子写哪天。
func When(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	if Today(t, now) {
		return Clock(t)
	}
	return Day(t, now)
}

// Span 是一段时间有多长。
func Span(d time.Duration) string {
	switch {
	case d < time.Second:
		return locales.SpanUnderSecond()
	case d < time.Minute:
		return locales.SpanSeconds(int(d.Seconds()))
	case d < time.Hour:
		return locales.SpanMinutes(int(d.Minutes()))
	}
	h, m := int(d.Hours()), int(d.Minutes())%60
	if m == 0 {
		return locales.SpanHours(h)
	}
	return locales.SpanHoursMinutes(h, m)
}

// Clip 是放到哪、一共多长，照播放器的写法：1:05，过了一小时 1:02:03。
func Clip(d time.Duration) string {
	t := int(max(d, 0) / time.Second)
	if t >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", t/3600, t/60%60, t%60)
	}
	return fmt.Sprintf("%d:%02d", t/60, t%60)
}

// Bytes 是文件有多大。
func Bytes(n int64) string {
	switch {
	case n < 1<<10:
		return locales.SizeBytes(int(n))
	case n < 1<<20:
		return locales.SizeKB(int(n >> 10))
	}
	return locales.SizeMB(i18n.FormatNumber(i18n.Locale(), float64(n)/(1<<20), i18n.NumberOptions{MinFractionDigits: 1, MaxFractionDigits: 1}))
}

// Amount 是一个大数，不带单位：中文按万说，英文按千和百万说，最多一位小数。
func Amount(n int64) string {
	return spaced(i18n.FormatNumber(i18n.Locale(), n, i18n.NumberOptions{Notation: i18n.CompactShort, MaxFractionDigits: 1}))
}

// Tokens 是用了多少 token。
func Tokens(n int64) string { return locales.Tokens(Amount(n)) }

// Percent 是百分之几，share 是 1 就是全部。
func Percent(share float64) string {
	return i18n.FormatNumber(i18n.Locale(), share, i18n.NumberOptions{Percent: true})
}

// Used 是用掉了上限的几成，快到了才说，八成以前是空的。没有上限就没有这回事。
func Used(spent, limit int64) string {
	switch {
	case limit <= 0 || spent*10 < limit*8:
		return ""
	case spent >= limit:
		return locales.LimitReached()
	case spent*10 >= limit*9:
		return locales.LimitNear90()
	}
	return locales.LimitNear80()
}

// Ems 估一句话有多宽，以一个汉字为 1，别的字算半个。只用来决定放不放得下，不拿它排版。
func Ems(text string) (n float32) {
	for _, r := range text {
		if r >= 0x2e80 {
			n++
		} else {
			n += 0.5
		}
	}
	return n
}

// Count1 是一个数。
func Count1(n int) string { return i18n.FormatNumber(i18n.Locale(), n, i18n.NumberOptions{}) }

// List 把几个名字连成一串，空的跳过。
func List(names ...string) string { return join(names, locales.JoinList) }

// Say 把几截话连成读屏念的一句，空的跳过。
func Say(parts ...string) string { return join(parts, locales.JoinPause) }

func join(parts []string, two func(a, b string) string) string {
	out := ""
	for _, p := range parts {
		switch {
		case p == "":
		case out == "":
			out = p
		default:
			out = two(out, p)
		}
	}
	return out
}
