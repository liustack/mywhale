// Package spending 是花费：没有你看着时最多花多少，今天花了多少。都按 token 算，
// 你在旁边的对话不限。
package spending

// Limits 是三道上限，到了就做完手上这一步停下。设置里只定一天的，另外两道是应用定的，
// 一件后台任务在它的卡片上放宽，例行任务在它自己的表单里改。今天的到了，在说到了的那一行和「需要你的」里就地放宽。
type Limits struct {
	Day  int64 // 全部鲸鱼一天加起来
	Task int64 // 一个后台任务
	Run  int64 // 例行任务的一次
}

// Part 是花在了哪。
type Part struct {
	What  string // 后台任务的名字，或者鲸鱼的名字
	Spent int64
	Whale int64
	Task  int64 // 0 是在对话里
}

// Today 是今天没有你看着时花的。
type Today struct {
	Spent   int64
	Guessed int64 // 其中多少是估的：停掉和出错的那几次没有账单，按多的算
	Limit   int64
	Parts   []Part // 花得多的在前
	// Held 是到了上限停下、等着放宽的有几件：中断了的支线，没跑成的自动化。没到上限是 0。
	Held int
}

// Over 报告今天的上限是不是用完了。
func (t Today) Over() bool { return t.Limit > 0 && t.Spent >= t.Limit }

// Purse 管着花费。
type Purse interface {
	Limits() (Limits, error)
	// SetDay 定一天最多花多少，要大于 0。
	SetDay(n int64) error
	Today() (Today, error)
	// Widen 把今天的上限放宽到 n（要比现在的大），因为这道上限停下的一律接着做，返回接着做了几件。
	Widen(n int64) (goneOn int, err error)
	Watch(fn func()) (stop func())
}
