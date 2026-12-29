// Package chat 是对话：每头鲸鱼一条，永远接着聊。这里有界面需要的数据和动作，
// 对话里每一种条目的画法，以及输入区。
package chat

import (
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/whales"
)

// Kind 是对话里一条的种类。
type Kind string

const (
	User     Kind = "user"
	Whale    Kind = "whale"
	Tool     Kind = "tool"
	Progress Kind = "progress" // 任务报的一句进度，在 Text 里
	Approval Kind = "approval"
	Question Kind = "question"
	Task     Kind = "task"
	Offer    Kind = "offer" // 鲸鱼建议设成自动化的一件事
	Way      Kind = "way"   // 鲸鱼问一件活以后是不是都这样做
	Handoff  Kind = "handoff"
	File     Kind = "file"
	Notice   Kind = "notice"
	Trial    Kind = "trial" // 试了一次自动化，一行，在 Text 里
)

// Delivery 是你的一句话送到哪了。
type Delivery string

const (
	Sending Delivery = "sending"
	Sent    Delivery = "sent"
	Unsent  Delivery = "unsent" // 没发出去，可以重试
)

// Attachment 是随一句话带的图片、文件或文件夹。文件夹不抄一份，也不上传，鲸鱼照着 Path 去看。
type Attachment struct {
	Name   string
	Path   string
	Size   int64       // 文件夹不算多大，是 0
	Shape  files.Shape // how large what is in it is, for the room its picture takes
	Folder bool
	// InPlace 是说话时正看着的那个文件。它也不抄，鲸鱼要改就改 Path 那一份。只在发出去的路上用。
	InPlace bool
}

// look 是看它要用的。
func (a Attachment) look() files.File { return files.File{Name: a.Name, Path: a.Path, Shape: a.Shape} }

// Step 是鲸鱼用工具做的一步。
type Step struct {
	Do     Deed     // 读、改、运行、搜索
	Held   Held     // 没照平常做下来的缘故，空的是照常
	Object string   // 文件、命令、要搜的词
	Files  []string // 对着做的文件，完整路径，别的步骤空着
	Output string   // 展开看的内容
	Failed bool
	Took   time.Duration
	// Now 是还在做的这一步此刻怎么说，空着就照它做的是哪一类事说。
	Now string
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
	Back bool
	// Forward 是转发：What 是你在 From 那里说的原话，回答在 To 那头，不回来。
	Forward bool
	// Opening 是 From 提议了 To 这头新鲸鱼，你同意以后交给它开工的那段开头。也是转发，只是 What 是 From 写的，不是你的话。
	Opening bool
	// Files 是跟着开头一起交过去的文件：你在提议的那头说那句话时给的。只在新的那头有。
	Files  []Attachment
	Status HandoverStatus
	Reason string // 没回成是为什么
	// Reply 是转发在说话这头的那张回复卡：那头的回答此刻是什么样。只有说话这头的那一行有，以前的转发没有。
	Reply *Reply
}

// Reply 是一张回复卡上那头的回答。回答只存在那头的对话里，这里是引擎现读给界面的，不进这头鲸鱼的上下文。
type Reply struct {
	State ReplyState
	Text  string    // 上一次的回答：在回、没回成的时候是再上一次的，没有就空着
	At    time.Time // 回答是什么时候的
	Why   string    // 没回成是为什么，接在一句话中间
	Gone  bool      // 那头删了，回答跟着没了
}

// ReplyState 是回答到哪一步了。取值和 engine 包一致。
type ReplyState string

const (
	ReplyComing ReplyState = "coming" // 那头在回，或者马上就回
	ReplyGiven  ReplyState = "given"
	ReplyNone   ReplyState = "none"
)

// HandoverStatus 是请求到哪一步了。取值和 engine 包一致。
type HandoverStatus string

const (
	HandoverOpen   HandoverStatus = "open"
	HandoverDone   HandoverStatus = "done"
	HandoverFailed HandoverStatus = "failed"
)

// Tried 是试的那一次：哪一条自动化，是不是还在试。
type Tried struct {
	Routine int64
	Now     bool
}

// NoticeKind 是系统提示的种类。
type NoticeKind string

const (
	NoticeStopped NoticeKind = "stopped" // 你让它停了
	NoticeOffline NoticeKind = "offline"
	NoticeError   NoticeKind = "error"
	NoticeAlarm   NoticeKind = "alarm" // 批准了却没做，没同意就做了
	NoticeInfo    NoticeKind = "info"
	// NoticeReminder 是到点跟你说的一句：你要的提醒，或者等的文件到最晚时间也没来。
	// Text 是那句话，Detail 写它是提醒、本来是几点的。
	NoticeReminder NoticeKind = "reminder"
	// NoticeMemory 是记忆里的一处改动：记住了、改了、忘掉了、找回了。Text 是那句话，撤销过也不变，
	// Detail 是引的原话。Undo 是还能撤销，撤销过的 Undo 是假的。Recalls 是一件活怎么做的那一篇，
	// 能打开看。撤销过的还留着，只说这一行原来能打开，界面照原来的样子排，字才不挪。
	NoticeMemory NoticeKind = "memory"
)

// Entry 是对话里的一条。按 Kind 只用其中一部分字段。
type Entry struct {
	ID   int64
	Kind Kind
	At   time.Time

	// Text 是用户的话、鲸鱼的话、提示的正文。后台任务的卡片上是它怎么来的，多半空着。
	Text        string
	Writing     bool // 鲸鱼的话还在往外写
	Delivery    Delivery
	Attachments []Attachment
	Points      []kit.Pointed // 你说这句话时指着的几处

	Activity *Activity
	Request  *approvals.Request
	Question *approvals.Question
	Task     int64         // 哪个后台任务。卡片和它收尾的那句提示都有
	Run      *routines.Run // 是例行任务做的这一次
	Offer    *routines.Offer
	Way      *memories.Offer
	Handover *Handover
	Trial    *Tried
	Files    []artifacts.File // 一次交的几个文件，Text 是它顺便说的一句
	Notice   NoticeKind
	Detail   string         // 提示的补充，停下时列已经做了什么
	Matter   *whales.Matter // 提示说的是鲸鱼给自己起了名字、写下目标
	Undo     bool           // 提示说的那件事能撤销
	Recalls  int64          // 提示说的是记住了怎么做一件活，是哪一条记忆，能打开看
	Connect  string         // 提示说的是鲸鱼要用这样东西，开关却关着，或者系统没让。浏览器、日历、提醒事项，还是操作电脑
	Cut      bool           // 上面那段话写到长度上限被截断了，说一声就接着写
	Widen    bool           // 提示说的是今天的上限到了，还没放宽就能就地放宽
}

// Pace 是鲸鱼这会儿在不在干活，输入区的按钮照着它变。
type Pace string

const (
	Resting   Pace = "resting"
	Busy      Pace = "busy"      // 它自己在这条对话里干活，谁也没在等
	Waiting   Pace = "waiting"   // 没完，也停得下，可它这会儿没在干：等你定，等前面的让出文件夹，或者只有支线、留下的命令在跑
	Stopping  Pace = "stopping"  // 正在停
	Unstopped Pace = "unstopped" // 停不掉，还在跑。话和「再停一次」都在支线那张卡片上，输入区不跟着转
)

// CanStop 报告有没有东西可停。
func (p Pace) CanStop() bool { return p == Busy || p == Waiting }

// Event 是对话里的一个变化。
type Event struct {
	// Added、Changed 给整条，Grew 给 ID 和新增的文字，Paced 给 Pace，Drafting 给 Step。
	What  EventKind
	Entry Entry
	Text  string
	Pace  Pace
	// Step 是它正写着、写完才动手的那一步，比如一个很长的文件。空的就是没有，或者不知道是哪个。
	Step Step
}

// EventKind 是变化的种类。
type EventKind uint8

const (
	Added EventKind = iota + 1
	Changed
	Grew
	Removed
	Paced
	Drafting
)

// Draft 是要发的一句话。
type Draft struct {
	Text        string
	Attachments []Attachment
	// Points 是话里指着的几处。只指不说的不算有话。
	Points []kit.Pointed
	// NewGoal 是说的是一个新目标：卡片当场就在，鲸鱼接着写上代号和目标。只有小鲸收。
	NewGoal bool
}

// Empty 报告有没有东西可发。
func (d Draft) Empty() bool { return d.Text == "" && len(d.Attachments) == 0 }

// Hit 是搜到的一条。
type Hit struct {
	Whale, Entry int64
	// Task 不是 0，这一条就在那个后台任务自己的那段对话里，Card 是后台任务的卡片在主对话的哪一条。
	Task, Card int64
	Text       string // 提到它的那一段，一行
	At         time.Time
}

// Conversations 是每头鲸鱼的那条对话。
type Conversations interface {
	// Entries 给 before 之前最近的 n 条，旧的在前。before 是 0 就从最新的算起。
	Entries(whale, before int64, n int) []Entry
	// Watch 给最近的 n 条和这会儿忙不忙，并把这之后的变化按发生的顺序交给 fn，
	// 可能来自任何协程。两样一次拿到，中间不会漏掉或重复一段。它正写着一步的话，返回之前就先交一个 Drafting。
	Watch(whale int64, n int, fn func(Event)) (now []Entry, pace Pace, stop func())
	// Inside 看一个任务自己的那段经过：它说的、做的、问你的，你跟它说的。给法和 Watch 一样，
	// InsideEntries 往前翻。
	Inside(task int64, n int, fn func(Event)) (now []Entry, pace Pace, stop func())
	InsideEntries(task, before int64, n int) []Entry
	// TellInside 把话交给一个任务，记在它自己的经过里。在做的当场听到，做完的被叫醒接着做，
	// 断了的接着做，停了的不收。和 Send 一样交出去就返回。
	TellInside(task int64, d Draft) error
	// Send 把话交出去就返回，那一条马上以「发送中」出现。鲸鱼忙着也能发。
	Send(whale int64, d Draft) error
	// ReplyOnCard 把你在一张回复卡上写的话交给转发去的那头，像你在它那里说的一样，不经过这头鲸鱼。
	// entry 是 whale 的对话里那张卡片。和 Send 一样交出去就返回，那头的回答到了，卡片跟着换。
	ReplyOnCard(whale, entry int64, d Draft) error
	Retry(whale, entry int64) error
	// Begin 用第一句话建一头鲸鱼，返回时它和这句话都有了。出错就是两样都没有，
	// 同一份再给一次是再试一次，不会变成两头。
	Begin(d Draft) (whale int64, err error)
	// Amend 改上一句再发一遍。原来带的附件还在，d 里的加在后面。
	Amend(whale, entry int64, d Draft) error
	// Undo 撤销一行提示说的那件事，那一行的 Undo 是真的才能叫。
	Undo(whale, entry int64) error
	// ChangeBack 把鲸鱼给自己改的名字、目标改回去，那一行的 Matter.Back 是真的才能叫。
	ChangeBack(whale, entry int64) error
	// Connected 告诉鲸鱼它要用的那一样能用了，它接着做。which 是 Entry.Connect 那几样，
	// 只在卡片上拨开、什么都不差了以后叫。还用不了就是错。
	Connected(whale int64, which string) error
	Stop(whale int64) error
	// Draft 是写了一半没发的话，SaveDraft 记下它，每打一个字都可以叫。
	Draft(whale int64) string
	SaveDraft(whale int64, text string)
	// Private 报告一个路径是不是应用自己的东西，那些不能当附件。鲸鱼做出来的不算。
	Private(path string) bool
	// Search 找说过的话，新的在前，最多 n 条。
	Search(q Quest, n int) []Hit
}

// Quest 是要找什么话。除了 Text，空着的就不限。
type Quest struct {
	Text  string
	Whale int64
	Since time.Time // 从这一刻起，这一刻也算
	Until time.Time // 到这一刻止，这一刻不算
}
