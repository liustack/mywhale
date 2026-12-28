// Package memories 是记忆：鲸鱼记住了什么，每条都说得出来由。
package memories

import (
	"time"

	"github.com/liustack/mywhale/locales"
)

// Changed 是你改的这会儿，它在别处也被改过了。
type Changed struct{}

func (Changed) Error() string { return locales.SkillsChangedMeanwhile() }

// Origin 是一条记忆从哪来。取值和 memory 包一致。
type Origin string

const (
	Said     Origin = "user"     // 你说的，或者你自己写的
	Inferred Origin = "inferred" // 它自己推断的
	External Origin = "external" // 从外面的内容里带进来的
)

// Memory 是记住的一件事。
type Memory struct {
	ID   int64
	Text string
	// Job 是一件活叫什么，Full 是它怎么做的全文，Markdown。多数记忆两样都空着，要么都有。
	Job, Full string

	Origin Origin
	Source string // 那句原话，只有你说的才有
	Entry  int64  // 原话在对话里的哪一条，0 是对话里没有
	At     time.Time
	Shared bool // 我的资料，所有鲸鱼都知道
	// Resident 是它时时记着，不用想起来才有。Confirmed 是你确认过。
	Resident, Confirmed bool
}

// Version 是一条记忆在一段时间里的样子。
type Version struct {
	Text, Full string
	At         time.Time
	Mine       bool // 你写的，不是它写的
}

// OfferStatus 是一条建议怎么样了。取值和 memory 包一致。
type OfferStatus string

const (
	OfferOpen     OfferStatus = "open"
	OfferTaken    OfferStatus = "taken"
	OfferDeclined OfferStatus = "declined"
	OfferUndone   OfferStatus = "undone"  // 收下以后又撤销了
	OfferDropped  OfferStatus = "dropped" // 你自己开口定了，或者换成了更新的一条，不用再问
)

// Offer 是鲸鱼问你一件活以后是不是都这样做。你点了才记。
type Offer struct {
	ID         int64
	Job        string
	Text, Full string
	Was        string // 改的是已经记着的，这是原来的全文，没有就空着
	Outside    bool   // 它提这个的那一回合读过网页或外来的文件
	Status     OfferStatus
	Memory     int64 // 收下以后是哪一条记忆
}

// Change 是整理记录里的一处改动。
type Change struct {
	Text string // 记的事，或者忘掉的那件
	Was  string // 换掉了哪句，没有就空着
	Gone bool   // 是忘掉
}

// Tidy 是鲸鱼自己整理了一次：上下文快满了，或者要换个新会话之前。对话里不显示。
type Tidy struct {
	ID      int64
	At      time.Time
	Done    bool   // 整理成了没有
	Note    string // 它写给自己的交接
	Changes []Change
}

// Book 是一头鲸鱼的记忆。
type Book interface {
	Memories(whale int64) []Memory // 新的在前
	// Find 给一条记忆现在的样子。它后来换成了新的一条，给新的那条。忘掉了就没有。
	Find(whale, id int64) (Memory, bool)
	Watch(fn func()) (stop func())
	// Rewrite 改一条记忆，was 是你改之前看到的样子。这会儿它在别处也被改过的，不盖掉，给 Changed。
	Rewrite(was Memory, text, full string) error
	// Versions 是一条记忆先后的样子，新的在前，第一个就是现在的。
	Versions(id int64) ([]Version, error)
	// Keep 替你跟鲸鱼说 text：到 entry 为止的做法，以后都照着来。它写下来就记住了。
	Keep(whale, entry int64, text string) error
	// Take 收下一条建议，Decline 只这一次，TakeBack 撤销收下的。
	Take(offer int64) error
	Decline(offer int64) error
	TakeBack(offer int64) error
	Forget(id int64) error
	// Restore 撤销 Forget。
	Restore(id int64) error
	// Confirm 是你说这条没错，它从此时时记着。
	Confirm(id int64) error
	// SetResident 让它时时记着，或者只在想得起来的时候用。
	SetResident(id int64, on bool) error
	// Tidies 是整理记录，新的在前。UndoTidy 把一次整理改的整批撤销。
	Tidies(whale int64) []Tidy
	UndoTidy(whale, id int64) error
}
