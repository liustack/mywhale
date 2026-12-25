package chat

// Inside 把一个后台任务自己的那段对话当成一条只能看的对话。只有看用得到的那几样能叫。
type Inside struct {
	Conversations
	Task int64
}

// Entries 往前翻。
func (n Inside) Entries(_, before int64, count int) []Entry {
	return n.InsideEntries(n.Task, before, count)
}

// Watch 从这会儿看起。
func (n Inside) Watch(_ int64, count int, fn func(Event)) ([]Entry, Pace, func()) {
	return n.Inside(n.Task, count, fn)
}

// Draft 没有草稿，没地方写。
func (Inside) Draft(int64) string { return "" }

// SaveDraft 什么都不记。
func (Inside) SaveDraft(int64, string) {}
