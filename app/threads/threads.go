// Package threads 是消息串：就某条消息另开一串聊。鲸鱼在串里知道那条消息之前聊过的，
// 串里的话不回到主对话。这里有界面需要的数据和动作。
//
// 串里的一条和主对话里的一样，都是 chat.Entry，重发、改了再发、撤销也一样叫
// chat.Conversations 的 Retry、Amend、Undo。审批和提问的卡片一样交给 approvals.Desk。
package threads

import "github.com/liustack/mywhale/app/chat"

// Can 报告一条下面能不能开串：你说的话、鲸鱼写完的话、交接和文件可以，
// 卡片和应用自己说的话不行。
func Can(e chat.Entry) bool {
	switch e.Kind {
	case chat.User:
		return e.Delivery == chat.Sent
	case chat.Whale:
		return !e.Writing
	case chat.Handoff, chat.File:
		return true
	}
	return false
}

// Sides 是全部的串。root 是串挂在哪条消息下面，就是那一条的 Entry.ID。
type Sides interface {
	// Threads 是一头鲸鱼的串，最近有新话的在前。没说过话的不算。
	Threads(whale int64) []chat.Side
	// Watch 在哪条串有变化时叫一声 fn，可能来自任何协程。
	Watch(fn func()) (stop func())
	// Root 是串挂着的那一条，不在那头鲸鱼的主对话里就是假。
	Root(whale, root int64) (chat.Entry, bool)

	// Entries 和 Open 同 chat.Conversations 的 Entries 和 Watch。没人说过话的串是空的。
	Entries(whale, root, before int64, n int) []chat.Entry
	Open(whale, root int64, n int, fn func(chat.Event)) (now []chat.Entry, pace chat.Pace, stop func())
	// Send 在串里说一句，头一句就把串开起来。
	Send(whale, root int64, d chat.Draft) error
	// Stop 只停这一串，主对话和别的串照常。
	Stop(whale, root int64) error
	// Seen 说用户看过这一串了，未读清零。
	Seen(whale, root int64)
}
