package chat

import "github.com/liustack/mywhale/app/tasks"

// Inside 把一个任务自己的那段经过当成一条对话：看它说的、做的、问你的，也能直接跟它说话。
type Inside struct {
	Conversations
	Task  int64
	Board tasks.Board
}

// Entries 往前翻。
func (n Inside) Entries(_, before int64, count int) []Entry {
	return n.InsideEntries(n.Task, before, count)
}

// Watch 从这会儿看起。
func (n Inside) Watch(_ int64, count int, fn func(Event)) ([]Entry, Pace, func()) {
	return n.Inside(n.Task, count, fn)
}

// Send 把话交给这个任务，不进目标的对话。
func (n Inside) Send(_ int64, d Draft) error { return n.TellInside(n.Task, d) }

// Stop 停下这个任务。
func (n Inside) Stop(int64) error { return n.Board.Stop(n.Task) }

// Amends 报告上一句能不能改：任务里说过的话收不回来，只能再说一句。
func (Inside) Amends() bool { return false }

// Draft 没有草稿，没地方写。
func (Inside) Draft(int64) Draft { return Draft{} }

// SaveDraft 什么都不记。
func (Inside) SaveDraft(int64, Draft) {}
