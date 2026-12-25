// Package approvals 是审批和提问：鲸鱼要做有后果的事先问你，或者让你选一个。
package approvals

import "time"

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
}

// Request 是一张审批。
type Request struct {
	ID       int64
	Whale    int64
	Title    string // 要做什么
	Why      string // 为什么要做
	Dir      string // 在哪个目录
	Commands []string
	Changes  []Change
	// Loses 是批准了就收不回来的：会删、会盖掉、会丢掉没存的改动。Title 里写着是什么。
	// 不是的那些不等于没有后果，只是不知道，界面上什么都不多说。
	Loses bool
	// Opaque 是拿不到具体内容。这时卡片明说看不到，不装作没事。
	Opaque bool
	// Raw 是上面几样都装不下的部分的原文：不认识的动作，多出来的参数。
	Raw     string
	Verdict Verdict
	// Again 是作废了还能再批准：它会照原样重做，做的事变了就再问你。
	Again bool
	// Skill 是一份技能草稿的号，别的审批是 0。要改了字再收下，去 skills.Library 的 Accept。
	Skill int64
	// NewWhale 是提议把一件事交给一头新鲸鱼。
	NewWhale bool
	At       time.Time
}

// Option 是提问里的一个选项。
type Option struct{ Title, Detail string }

// Question 是鲸鱼问你的一个选择题。
type Question struct {
	ID      int64
	Whale   int64
	Ask     string
	Options []Option
	Multi   bool // 能选好几个
	// Picked 是你选的第几个，从小到大，没选是空的。Reply 是你自己写的回答。能选好几个的，两样可以都有。
	Picked []int
	Reply  string
	// Lapsed 是没答就作废了，不用答了。
	Lapsed bool
	At     time.Time
}

// Answered 报告答过没有。
func (q Question) Answered() bool { return len(q.Picked) > 0 || q.Reply != "" }

// Desk 收你的决定。
type Desk interface {
	// Approve 批准一张，作废了还能再批准的也行。
	Approve(id int64) error
	Deny(id int64) error
	// Proposed 是同意了一张「交给一头新鲸鱼」以后建出来的那头。Approve 返回时它已经在了，
	// 该对它说的话已经是它的草稿。不是这种卡片，或者它后来删了，就是 0。
	Proposed(id int64) (whale int64)
	// Answer 回答一个提问：选了第几个，自己写了什么。只能选一个的给了几个就不收。
	Answer(id int64, picked []int, reply string) error
}
