// Package chat 是对话：每头鲸鱼一条，永远接着聊。这里有界面需要的数据和动作，
// 对话里每一种条目的画法，以及输入区。
package chat

import (
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/routines"
)

// Kind 是对话里一条的种类。
type Kind string

const (
	User     Kind = "user"
	Whale    Kind = "whale"
	Tool     Kind = "tool"
	Approval Kind = "approval"
	Question Kind = "question"
	Task     Kind = "task"
	Handoff  Kind = "handoff"
	File     Kind = "file"
	Notice   Kind = "notice"
)

// Delivery 是你的一句话送到哪了。
type Delivery string

const (
	Sending Delivery = "sending"
	Sent    Delivery = "sent"
	Unsent  Delivery = "unsent" // 没发出去，可以重试
)

// Attachment 是随一句话带的图片或文件。
type Attachment struct {
	Name  string
	Path  string
	Size  int64
	Image []byte // 图片的内容，不是图片就空着
}

// Step 是鲸鱼用工具做的一步。
type Step struct {
	Do     Deed   // 读、改、运行、搜索
	Held   Held   // 没照平常做下来的缘故，空的是照常
	Object string // 文件、命令、要搜的词
	Output string // 展开看的内容
	Failed bool
	Took   time.Duration
}

// Activity 是连着的一串工具动作，默认折成一行。
type Activity struct {
	Running bool
	Steps   []Step
}

// Handover 是鲸鱼之间的一次交接。请求在两边的对话里各有一条，回话只在请求的那边。
type Handover struct {
	From, To int64
	// FromName 和 ToName 是当时的名字，那头鲸鱼后来删了也还在。
	FromName, ToName string
	What             string // 要它做什么，或者它回的话
	// Back 是回话：From 是干活的那头，To 是当初请求的那头。
	Back   bool
	Status HandoverStatus
	Reason string // 没回成是为什么
}

// HandoverStatus 是请求到哪一步了。取值和 engine 包一致。
type HandoverStatus string

const (
	HandoverOpen   HandoverStatus = "open"
	HandoverDone   HandoverStatus = "done"
	HandoverFailed HandoverStatus = "failed"
)

// NoticeKind 是系统提示的种类。
type NoticeKind string

const (
	NoticeStopped NoticeKind = "stopped" // 你让它停了
	NoticeOffline NoticeKind = "offline"
	NoticeError   NoticeKind = "error"
	NoticeAlarm   NoticeKind = "alarm" // 批准了却没做，没同意就做了
	NoticeInfo    NoticeKind = "info"
)

// Entry 是对话里的一条。按 Kind 只用其中一部分字段。
type Entry struct {
	ID   int64
	Kind Kind
	At   time.Time

	// Text 是用户的话、鲸鱼的话、提示的正文。长活的卡片上是它怎么来的，多半空着。
	Text        string
	Writing     bool // 鲸鱼的话还在往外写
	Delivery    Delivery
	Attachments []Attachment

	Activity *Activity
	Request  *approvals.Request
	Question *approvals.Question
	Task     int64         // 哪件长活。卡片和它收尾的那句提示都有
	Run      *routines.Run // 是例行任务做的这一次
	Handover *Handover
	Files    []artifacts.File // 一次交的几个文件，Text 是它顺便说的一句
	Notice   NoticeKind
	Detail   string // 提示的补充，停下时列已经做了什么
	Undo     bool   // 提示说的那件事能撤销
	Cut      bool   // 上面那段话写到长度上限被截断了，说一声就接着写

	Side *Side // 这条下面的那一串，没人在下面说过话就是 nil
}

// Side 是一条消息下面的那一串话，在主对话里只露这么多。
type Side struct {
	Root    int64 // 挂在哪条消息下面
	Whale   int64
	Replies int // 你和鲸鱼一共说了几条
	Unread  int
	Last    string // 最后说的，一行
	Mine    bool   // 最后那句是你说的
	At      time.Time
	Pace    Pace
	Waiting bool   // 里面有事等你定
	Doing   string // 此刻在做什么，闲着就空着
}

// Pace 是鲸鱼这会儿在不在干活，输入区的按钮照着它变。
type Pace string

const (
	Resting  Pace = "resting"
	Busy     Pace = "busy"
	Stopping Pace = "stopping" // 正在停
)

// Event 是对话里的一个变化。
type Event struct {
	// Added、Changed 给整条，Grew 给 ID 和新增的文字，Paced 给 Pace。
	What  EventKind
	Entry Entry
	Text  string
	Pace  Pace
}

// EventKind 是变化的种类。
type EventKind uint8

const (
	Added EventKind = iota + 1
	Changed
	Grew
	Removed
	Paced
)

// Draft 是要发的一句话。
type Draft struct {
	Text        string
	Attachments []Attachment
}

// Empty 报告有没有东西可发。
func (d Draft) Empty() bool { return d.Text == "" && len(d.Attachments) == 0 }

// Hit 是搜到的一条。
type Hit struct {
	Whale, Entry int64
	Thread       int64  // 在哪条消息下面的串里，0 是主对话
	Text         string // 提到它的那一段，一行
	At           time.Time
}

// Conversations 是每头鲸鱼的那条对话。
type Conversations interface {
	// Entries 给 before 之前最近的 n 条，旧的在前。before 是 0 就从最新的算起。
	Entries(whale, before int64, n int) []Entry
	// Watch 给最近的 n 条和这会儿忙不忙，并把这之后的变化按发生的顺序交给 fn，
	// 可能来自任何协程。两样一次拿到，中间不会漏掉或重复一段。
	Watch(whale int64, n int, fn func(Event)) (now []Entry, pace Pace, stop func())
	// Inside 看一件长活自己的那段对话：它说的、做的、问你的。给法和 Watch 一样，
	// 没人往里打字，所以只能看。InsideEntries 往前翻。
	Inside(task int64, n int, fn func(Event)) (now []Entry, pace Pace, stop func())
	InsideEntries(task, before int64, n int) []Entry
	// Send 把话交出去就返回，那一条马上以「发送中」出现。鲸鱼忙着也能发。
	Send(whale int64, d Draft) error
	Retry(whale, entry int64) error
	// Amend 改上一句再发一遍。原来带的附件还在，d 里的加在后面。
	Amend(whale, entry int64, d Draft) error
	// Undo 撤销一行提示说的那件事，那一行的 Undo 是真的才能叫。
	Undo(whale, entry int64) error
	Stop(whale int64) error
	// Draft 是写了一半没发的话，SaveDraft 记下它，每打一个字都可以叫。
	Draft(whale int64) string
	SaveDraft(whale int64, text string)
	// Search 在所有对话里找提到 query 的，新的在前，最多 n 条。
	Search(query string, n int) []Hit
}
