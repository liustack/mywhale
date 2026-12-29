// Package approvals 是审批和提问：鲸鱼要做有后果的事先问你，或者让你选一个。
package approvals

import (
	"image"
	"time"

	"github.com/liustack/mywhale/locales"
)

// Verdict 是一张审批的结果。
type Verdict string

const (
	Pending  Verdict = "pending"
	Approved Verdict = "approved"
	Denied   Verdict = "denied"
	Lapsed   Verdict = "lapsed" // 发起它的那一回没了，不用定了
)

// Change 是要改的一个文件。
type Change struct {
	Path          string // 写给人看的，不一定是完整路径
	File          string // 盘上现有的那个文件的完整路径，新写的没有
	Before, After string
	New, Removed  bool
	Prose         bool // 是一段话，不是代码或配置，一行写不下就折行
}

// Fact 是要改的一样东西里的一项：几点，在哪个日历。
type Fact struct {
	Icon string
	Name string // 是哪一项，读屏念它，画出来的只有图标。整句说清了的空着
	Now  string
	// Changes 是要从 Was 改成 Now。哪一边空着就是那时没有。
	Changes bool
	Was     string
}

// Request 是一张审批。
type Request struct {
	ID    int64
	Whale int64
	Title string // 要做什么
	Why   string // 为什么要做，或者应用要你知道的
	// Suggests 是鲸鱼自己说的理由，为什么该批准。它没说就空着，应用不替它编。
	Suggests string
	Dir      string // 在哪个目录
	Commands []string
	Changes  []Change
	// Facts 是要改的不是文件时，改的是什么，一行一样。Icon 是标题前的图标，空着就看上面几样。
	Facts []Fact
	Icon  string
	// Loses 是批准了就收不回来的：会删、会盖掉、会丢掉没存的改动。Title 里写着是什么。
	// 不是的那些不等于没有后果，只是不知道，界面上什么都不多说。
	Loses bool
	// Opaque 是拿不到具体内容。这时卡片明说看不到，不装作没事。
	Opaque bool
	// Trust 是这个外部工具能在卡片上改成以后直接用：能改东西，对方自己说它不删也不往外发。
	// 删除、发出去这类收不回的，和对方什么都没说的，都没有。
	Trust bool
	// Raw 是上面几样都装不下的部分的原文：不认识的动作，多出来的参数。
	Raw     string
	Verdict Verdict
	// Again 是作废了还能再批准：它会照原样重做，做的事变了就再问你。
	Again bool
	// Goal 是提议的一个新目标，别的审批是 nil。批准是照卡片上写的建好它。
	Goal *Goal
	// Stopped 是一件连着没做成、被停用了的例行任务，别的审批是 nil。批准是启用，拒绝是就让它停着。
	Stopped *Stopped
	// Reached 是鲸鱼说它的目标做成了，别的审批是 nil。批准是记下做成了，接着归档。
	Reached *Reached
	// Lost 是没能叫鲸鱼自己接着往下的：支线做完了，鲸鱼没接上。批准是让它接着，拒绝是等你下一句话。
	Lost bool
	// Stuck 是鲸鱼说它卡住了，或者守着的没守住，别的审批是 nil。没有按钮，你回一句它就收掉。
	Stuck *Stuck
	// Later 是你说了以后再说，到什么时候再提醒你。没推迟就是零值。推迟不等于定了，它还等着。
	Later time.Time
	// Yours 是浏览器里要你自己做的一步，别的审批是 nil。批准是做好了，拒绝是先不做。
	Yours *Yours
	// Site 是要在哪个网站上动手，别的审批是空的。Picture 是那个网页现在的样子，拿不到就是 nil。
	Site    string
	Picture image.Image
	At      time.Time
}

// Stopped 是一件被停用了的例行任务。
type Stopped struct {
	Routine int64
	Name    string
	Since   time.Time // 从哪一次起没做成
	Times   int       // 连着几次
	Why     string    // 最后一次怎么没做成
}

// Open 报告这张卡片这会儿要不要你定：还没定，也没推迟。
func (r Request) Open() bool { return r.Verdict == Pending && r.Later.IsZero() }

// PutOff 报告它还没定，你说了以后再说。
func (r Request) PutOff() bool { return r.Verdict == Pending && !r.Later.IsZero() }

// Final 报告批准了就收不回来：会删会盖的，和说做成了的（批准就归档）。快捷键批不动这些。
func (r Request) Final() bool { return r.Loses || r.Reached != nil }

// Answers 报告这张卡片能用行或不行来定。卡住、没守住的不能，你回一句话就是回答。
// 浏览器里要你做的一步也不能：做没做好只有你知道，快捷键不能替你说做好了。
func (r Request) Answers() bool { return r.Stuck == nil && r.Yours == nil }

// Label 是一张没定的审批在卡片外面的说法：左栏、胶囊、读屏。
func (r Request) Label() string {
	if r.Stopped != nil || r.Reached != nil || r.Stuck != nil || r.Yours != nil || r.Lost {
		return r.Title // 标题已经说清是什么事，没有谁在等你批准
	}
	if r.Goal != nil {
		return locales.ApprovalGoalLabel(r.Goal.Codename) // 按钮是「创建」，等的也是你创建
	}
	return locales.ApprovalLabel(r.Title)
}

// Option 是提问里的一个选项。
type Option struct {
	Title, Detail string
	Suggested     bool // 鲸鱼说它建议这个
}

// Question 是鲸鱼问你的一个选择题。
type Question struct {
	ID      int64
	Whale   int64
	Ask     string
	Notes   []string // 选之前该知道的，一条一行，在选项上面
	Options []Option
	Multi   bool // 能选好几个
	Closed  bool // 只能从这几个里选，不能自己写
	// Picked 是你选的第几个，从小到大，没选是空的。Reply 是你自己写的回答。能选好几个的，两样可以都有。
	Picked []int
	Reply  string
	// Lapsed 是没答就作废了，不用答了。
	Lapsed bool
	Later  time.Time // 同 Request.Later
	At     time.Time
}

// Answered 报告答过没有。
func (q Question) Answered() bool { return len(q.Picked) > 0 || q.Reply != "" }

// Open 和 PutOff 同 Request 的。
func (q Question) Open() bool   { return !q.Answered() && !q.Lapsed && q.Later.IsZero() }
func (q Question) PutOff() bool { return !q.Answered() && !q.Lapsed && !q.Later.IsZero() }

// Desk 收你的决定。
type Desk interface {
	// Approve 批准一张，作废了还能再批准的也行。
	Approve(id int64) error
	Deny(id int64) error
	// Trust 批准一张，从此这个工具哪头鲸鱼都直接用，和连接器里改成「直接用」是一回事。只给 Trust 是真的那张。
	Trust(id int64) error
	// TakeBrowser 把一头鲸鱼的浏览器窗口拿到前面，交给你。
	TakeBrowser(whale int64) error
	// AmendProposal 把一张新目标的卡片改成你写的代号和目标。
	AmendProposal(id int64, codename, goal string) error
	// Proposed 是同意了一张新目标以后建出来的那头。Approve 返回时它已经在了，
	// 拿着提议的那头替它写的开头开工了。不是这种卡片，或者它后来删了，就是 0。
	Proposed(id int64) (whale int64)
	// Answer 回答一个提问：选了第几个，自己写了什么。只能选一个的给了几个就不收。
	Answer(id int64, picked []int, reply string) error
	// Later 把一张还没定的先放着，返回什么时候再提醒你。什么都没有定，等着它的还等着。TakeUp 让它现在就回来。
	Later(id int64) (until time.Time, err error)
	TakeUp(id int64) error
}
