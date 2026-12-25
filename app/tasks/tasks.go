// Package tasks 是长活：界面需要的数据和动作，以及对话里和右侧栏里的长活卡片。
package tasks

import "time"

// Phase 是长活走到哪了。取值和 task 包一致。
type Phase string

const (
	Running          Phase = "running"
	AwaitingApproval Phase = "awaiting_approval"
	AwaitingAnswer   Phase = "awaiting_answer"
	AwaitingReview   Phase = "awaiting_review"
	Verified         Phase = "verified" // 做完了，应用核对过
	Claimed          Phase = "claimed"  // 鲸鱼说做完了
	Failed           Phase = "failed"
	Interrupted      Phase = "interrupted"
	Stopped          Phase = "stopped"
)

// Over 报告长活是不是已经不动了。
func (p Phase) Over() bool {
	switch p {
	case Verified, Claimed, Failed, Interrupted, Stopped:
		return true
	}
	return false
}

// Evidence 是做完的一条证据。
type Evidence struct {
	Kind     string // file、command、link
	Title    string // 文件名、命令、链接
	Detail   string // 命令的输出摘录，文件改于何时
	Verified bool
}

// Task 是一件长活。
type Task struct {
	ID       int64
	Whale    int64
	Title    string
	Phase    Phase
	Doing    string  // 此刻这一步在做什么
	Progress float64 // 0 到 1，小于 0 是说不准
	Step     int     // 第几步，从 1 起，0 是没有分步
	Steps    int
	Spent    int64 // 用了多少 token
	Guessed  int64 // 其中多少是估的：停掉和出错的那几次没有账单
	Limit    int64 // 最多用多少 token，0 是不限
	Started  time.Time
	Ended    time.Time
	Summary  string // 做完或停下时的一句话
	Evidence []Evidence
}

// Board 是全部长活。
type Board interface {
	Tasks(whale int64) []Task // 新的在前
	Task(id int64) (Task, bool)
	Watch(fn func()) (stop func())
	Stop(id int64) error
	// Accept 是你看过了，算做完。Return 是退回去接着做。
	Accept(id int64) error
	Return(id int64) error
}
