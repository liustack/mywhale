// Package tasks 是后台任务：界面需要的数据和动作，以及对话里和右侧栏里的后台任务卡片。
package tasks

import (
	"slices"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/files"
)

// Phase 是后台任务走到哪了。取值和 task 包一致。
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

// Over 报告后台任务是不是已经不动了。
func (p Phase) Over() bool {
	switch p {
	case Verified, Claimed, Failed, Interrupted, Stopped:
		return true
	}
	return false
}

// 证据的种类。取值和 task 包一致。后三种是应用自己从记录里找到的，不是鲸鱼交的。
const (
	Command = "command"
	Link    = "link"
	Tests   = "tests"
	Commits = "commits"
	Pull    = "pull_request"
)

// Evidence 是做完的一条证据。
type Evidence struct {
	Kind     string // 文件是 file，别的见上面
	Title    string // 文件名、命令、链接、PR 的号码、几个提交
	Path     string // 文件在哪，完整路径，别的种类空着
	URL      string // PR 在哪，点一下在浏览器里打开，别的种类空着
	Detail   string // 命令的输出摘录，测试过了几项，提交写了什么，没核对上的说为什么
	State    string // 应用自己找到的那几种右端写什么：测试过没过，PR 怎么样。空着就写核对上了没有
	Verified bool
}

// Step 是它做着的时候说的一句走到哪了，Entry 是经过里的哪一条。
type Step struct {
	Entry int64
	At    time.Time
	Text  string
}

// Quiet 是鲸鱼看过一轮的结果、决定不打扰你：什么时候，Text 是那一句，带着理由。
type Quiet struct {
	At   time.Time
	Text string
	Said string // 鲸鱼定了不出声以后还写下的话，原样
}

// FromKind 是一个任务的来处是哪一种。
type FromKind string

const (
	FromSaid    FromKind = "message" // 你说的话，或者给的文件
	FromRun     FromKind = "run"     // 自动化的一次运行
	FromForward FromKind = "forward" // 你在别的鲸鱼那里说的，转发来的
	FromWhale   FromKind = "handoff" // 别的鲸鱼交来的
)

// From 是一个任务的来处，点得回去：Whale 的对话里 Entry 那一条。Kind 空着是已经没处可回。
type From struct {
	Kind         FromKind
	Whale, Entry int64
	At           time.Time
	Text         string // 那句话，或者自动化的名字
	Files        string // 随话带的文件叫什么，几个连成一句
	Name         string // 从哪头鲸鱼来的，只有后两种有
}

// Origin 是一个后台任务怎么来的。都是 0 就是说不清。
type Origin struct {
	Entry    int64 // 对话里的哪一句话
	Routine  int64 // 哪件例行任务
	Handover int64 // 别的鲸鱼交来的哪一次
}

// Task 是一个后台任务。
type Task struct {
	ID       int64
	Whale    int64
	Card     int64 // 它的卡片是主对话里的哪一条
	Title    string
	Brief    string // 交代它做什么的原话
	Origin   Origin
	From     From   // 点回去的那一处
	Trail    []Step // 这一轮最近说过的几句走到哪了，旧的在前，不在做就没有
	Quiet    *Quiet // 鲸鱼看过这一轮的结果、没出声，没有就是 nil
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

	// Stopping 是按了停还没停干净，Left 是停不掉、还在跑的。
	Stopping bool
	Left     []string
	// Did 是停下或中断之前做了什么。
	Did []string
	// Stays 是它在哪些应用里已经点过、打过字，停下也收不回来。没有就空着。
	Stays string
	// Later 是中断了的你说了以后再说，到什么时候再提醒你。没推迟就是零值。推迟不等于定了，它还停着。
	Later time.Time
	// Resumes 是接着做时它还记得做到哪。不然它从头看起，只有交代的话和自己说过的话。
	Resumes bool
	// Requests 和 Questions 是它这会儿等着你定的事，和「需要你的」里的是同一批。
	Requests  []approvals.Request
	Questions []approvals.Question

	// Folder 是它改的你的文件夹，完整路径，空的是它在自己的文件夹里做。Copy 是那个文件夹的副本，
	// 另一个任务正改着原处时它在这里做，Branch 是副本上的分支。没开副本的这两样都空着。
	Folder, Copy, Branch string
	// Changed 是最近这一轮在文件夹里改了几个文件，-1 是数不清或者没有文件夹。
	Changed int
	// Behind 是它排在哪个任务后面等那个文件夹，写那个任务的名字。不在排队就空着。
	Behind string
	// Rounds 是它在你的文件夹里改过文件的那几轮，新的在前，见 Round。
	Rounds []Round
}

// Asks 报告它有没有等着你定的事，你推迟了的不算。
func (t Task) Asks() bool {
	return slices.ContainsFunc(t.Requests, approvals.Request.Open) || slices.ContainsFunc(t.Questions, approvals.Question.Open)
}

// Files 是证据里的文件。
func (t Task) Files() (out []files.File) {
	for _, e := range t.Evidence {
		if e.Path != "" {
			out = append(out, files.At(e.Path).By(t.Whale))
		}
	}
	return out
}

// Board 是全部后台任务。
type Board interface {
	Tasks(whale int64) []Task // 新的在前
	Task(id int64) (Task, bool)
	Watch(fn func()) (stop func())
	// Stop 按下就返回，停干净以前 Stopping 是真的。中断的那种按了就算不做了。
	Stop(id int64) error
	// Continue 让中断的接着做。limit 是新的上限，连已经用掉的一起算，0 是照原来的。
	Continue(id, limit int64) error
	// PutOff 把中断的先放着，返回什么时候再提醒你。什么都没有定，它还停着。TakeUp 让它现在就回来。
	PutOff(id int64) (until time.Time, err error)
	TakeUp(id int64) error
	// Accept 是你看过了，算做完。Return 是退回去接着做。
	Accept(id int64) error
	Return(id int64) error
	Restorer
}
