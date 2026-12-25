// Package memories 是记忆：鲸鱼记住了什么，每条都说得出来由。
package memories

import "time"

// Origin 是一条记忆从哪来。取值和 memory 包一致。
type Origin string

const (
	Said     Origin = "user"     // 你说的，或者你自己写的
	Inferred Origin = "inferred" // 它自己推断的
	External Origin = "external" // 从外面的内容里带进来的
)

// Memory 是记住的一件事。
type Memory struct {
	ID     int64
	Text   string
	Origin Origin
	Source string // 那句原话，只有你说的才有
	Entry  int64  // 原话在对话里的哪一条，0 是对话里没有
	At     time.Time
	Shared bool // 我的资料，所有鲸鱼都知道
	// Resident 是它时时记着，不用想起来才有。Confirmed 是你确认过。
	Resident, Confirmed bool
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
	Watch(fn func()) (stop func())
	Edit(id int64, text string) error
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
