// Package memories 是记忆：鲸鱼记住了什么，每条都说得出来由。
package memories

import "time"

// Memory 是记住的一件事。
type Memory struct {
	ID     int64
	Text   string
	Source string // 那句原话
	Entry  int64  // 原话在对话里的哪一条，0 是对话里没有
	At     time.Time
	Shared bool // 我的资料，所有鲸鱼都知道
}

// Book 是一头鲸鱼的记忆。
type Book interface {
	Memories(whale int64) []Memory // 新的在前
	Watch(fn func()) (stop func())
	Edit(id int64, text string) error
	Forget(id int64) error
	// Restore 撤销 Forget。
	Restore(id int64) error
}
