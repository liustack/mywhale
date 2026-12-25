// Package health 是挡在前面的问题：断网、没装 DeepSeek Harness、登录过期、额度用完这些，
// 每一种都说清下一步点哪里。
package health

// Problem 是一种问题。
type Problem string

const (
	None        Problem = ""
	Missing     Problem = "missing"       // 没装 DeepSeek Harness
	Unfamiliar  Problem = "unfamiliar"    // 装着的版本不认识
	Broken      Problem = "broken"        // DeepSeek Harness 起不来，或者老是自己退出
	SignedOut   Problem = "signed_out"    // 没登录或登录过期
	Offline     Problem = "offline"       // 断网
	OutOfCredit Problem = "out_of_credit" // 额度用完
	ModelError  Problem = "model_error"   // 模型出错
	NoMemory    Problem = "no_memory"     // 记忆暂时不可用
)

// Monitor 说此刻有什么问题，最要紧的一个。
type Monitor interface {
	Problem() Problem
	Watch(fn func()) (stop func())
	// Fix 做这个问题的下一步：打开安装页、重新登录、重试。
	Fix(p Problem) error
}
