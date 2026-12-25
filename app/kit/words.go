package kit

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/liustack/mywhale/theme"
)

func breath(ms int64) float32 {
	period := theme.Breathe.Milliseconds()
	return float32(0.5 - 0.5*math.Cos(2*math.Pi*float64(ms%period)/float64(period)))
}

// Clock 是几点几分。
func Clock(t time.Time) string { return t.Format("15:04") }

func days(a, b time.Time) int {
	y, m, d := a.Date()
	y2, m2, d2 := b.Date()
	return int(time.Date(y2, m2, d2, 12, 0, 0, 0, time.UTC).Sub(time.Date(y, m, d, 12, 0, 0, 0, time.UTC)).Hours() / 24)
}

var week = [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

// Day 是哪一天：今天、昨天、周几、几月几日。
func Day(t, now time.Time) string {
	switch d := days(t, now); {
	case d == 0:
		return "今天"
	case d == 1:
		return "昨天"
	case d == -1:
		return "明天"
	case d > 1 && d < 7, d < 0 && d > -7:
		return week[t.Weekday()]
	}
	if t.Year() == now.Year() {
		return fmt.Sprintf("%d 月 %d 日", int(t.Month()), t.Day())
	}
	return fmt.Sprintf("%d 年 %d 月 %d 日", t.Year(), int(t.Month()), t.Day())
}

// When 给列表用：今天写钟点，别的日子写哪天。
func When(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	if days(t, now) == 0 {
		return Clock(t)
	}
	return Day(t, now)
}

// Span 是一段时间有多长。
func Span(d time.Duration) string {
	switch {
	case d < time.Second:
		return "不到 1 秒"
	case d < time.Minute:
		return fmt.Sprintf("%d 秒", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟", int(d.Minutes()))
	}
	h, m := int(d.Hours()), int(d.Minutes())%60
	if m == 0 {
		return fmt.Sprintf("%d 小时", h)
	}
	return fmt.Sprintf("%d 小时 %d 分钟", h, m)
}

// Bytes 是文件有多大。
func Bytes(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d 字节", n)
	case n < 1<<20:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MB"
}

// Tokens 是用了多少 token。上万的按万说，留一位小数。
func Tokens(n int64) string {
	if n < 10_000 {
		return strconv.FormatInt(n, 10) + " token"
	}
	text := strconv.FormatFloat(float64(n)/10_000, 'f', 1, 64)
	return strings.TrimSuffix(text, ".0") + " 万 token"
}

// Used 是用掉了上限的几成，快到了才说，八成以前是空的。没有上限就没有这回事。
func Used(spent, limit int64) string {
	switch {
	case limit <= 0 || spent*10 < limit*8:
		return ""
	case spent >= limit:
		return "到上限了"
	case spent*10 >= limit*9:
		return "用了上限的九成"
	}
	return "用了上限的八成"
}

// Count1 是一个数。
func Count1(n int) string { return strconv.Itoa(n) }
