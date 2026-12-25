package threads

import "github.com/liustack/mywhale/app/chat"

// Talk 把一条消息下面的串当成一条对话，和主对话用同一套界面。头一条是串挂着的那条消息。
// 重发、改了再发、撤销照主对话的走。没发出去的草稿不存，关掉应用就没了。
type Talk struct {
	chat.Conversations
	Sides Sides
	Root  int64
}

// Entries 往前翻，翻到头是挂着的那一条。
func (t Talk) Entries(whale, before int64, n int) []chat.Entry {
	if before == t.Root {
		return nil
	}
	return t.top(whale, t.Sides.Entries(whale, t.Root, before, n), n)
}

// Watch 从这会儿看起。
func (t Talk) Watch(whale int64, n int, fn func(chat.Event)) ([]chat.Entry, chat.Pace, func()) {
	now, pace, stop := t.Sides.Open(whale, t.Root, n, fn)
	return t.top(whale, now, n), pace, stop
}

// top 在翻到头的那一页前面接上挂着的那一条。
func (t Talk) top(whale int64, es []chat.Entry, n int) []chat.Entry {
	if len(es) >= n {
		return es
	}
	e, ok := t.Sides.Root(whale, t.Root)
	if !ok {
		return es
	}
	e.Side = nil
	return append([]chat.Entry{e}, es...)
}

// Send 在串里说一句。
func (t Talk) Send(whale int64, d chat.Draft) error { return t.Sides.Send(whale, t.Root, d) }

// Stop 只停这一串。
func (t Talk) Stop(whale int64) error { return t.Sides.Stop(whale, t.Root) }

// Draft 不留草稿。
func (Talk) Draft(int64) string { return "" }

// SaveDraft 什么都不记。
func (Talk) SaveDraft(int64, string) {}
