// Package health 是挡在前面的问题：断网、没装 DeepSeek Harness、登录过期、额度用完这些，
// 每一种都说清下一步点哪里。
package health

import "time"

// Problem 是一种问题。
type Problem string

const (
	None        Problem = ""
	Missing     Problem = "missing"       // 没装 DeepSeek Harness
	NotFound    Problem = "not_found"     // 没找到，也没问到用户的命令都在哪，不一定是没装
	Unfamiliar  Problem = "unfamiliar"    // 装着的版本不认识
	Broken      Problem = "broken"        // DeepSeek Harness 起不来，或者老是自己退出
	SignedOut   Problem = "signed_out"    // 没登录或登录过期
	Offline     Problem = "offline"       // 断网
	OutOfCredit Problem = "out_of_credit" // 额度用完
	ModelError  Problem = "model_error"   // 模型出错
	NoMemory    Problem = "no_memory"     // 记忆暂时不可用
	NoKit       Problem = "no_kit"        // 用到时才拿的那组工具连不上
	RateLimited Problem = "rate_limited"  // 请求太多，要先等等
	ServerError Problem = "server_error"  // DeepSeek 的服务出错
	Uploaded    Problem = "uploaded"      // DeepSeek Harness 把会话记录传了出去，重开应用才能接着用
	WhaleBroken Problem = "whale_broken"  // 一头鲸鱼的工具没接上，别的照常
	NoSearch    Problem = "no_search"     // 账号没有联网搜索，鲸鱼照样干活
	NoSkill     Problem = "no_skill"      // 一头鲸鱼有开着的技能没拿到，别的照常
	NoConnector Problem = "no_connector"  // 一头鲸鱼有开着的连接器没连上，别的照常
	ModelGone   Problem = "model_gone"    // 一头鲸鱼选的模型账号用不了，换一个才接着做
	NoNotices   Problem = "no_notices"    // 系统不让弹通知
	// 下面两种是 MyWhale 自己的毛病，「再试一次」让卡住的接着走。
	InboxStuck Problem = "inbox_stuck" // 该叫醒鲸鱼的事过了 5 分钟还没送到
	WakeStuck  Problem = "wake_stuck"  // 一头鲸鱼该自己接着做，过了 10 分钟没开始，也说不出在等什么
)

// Alone 报告这个问题是不是只关一头鲸鱼的事，别的鲸鱼那里不用说。
func (p Problem) Alone() bool {
	return p == ModelError || p == WhaleBroken || p == NoMemory || p == NoKit || p == NoSkill || p == NoConnector || p == ModelGone || p == WakeStuck
}

// Item 是这会儿的一个问题。
type Item struct {
	Problem Problem
	Whale   int64  // 只关一头鲸鱼的事才有
	Detail  string // 原话，多半是英文
	Since   time.Time
}

// Monitor 说此刻有什么问题，最要紧的一个。
type Monitor interface {
	Problem() Problem
	// All 是这会儿的全部问题，最要紧的在前。
	All() []Item
	Watch(fn func()) (stop func())
	// Fix 做这个问题的下一步：打开安装页、重新登录、重试、重开应用。
	Fix(p Problem) error
}
