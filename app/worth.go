package app

import (
	"slices"
	"time"
)

// usual 是设置里定的，例行任务一次最多花多少。读不出来就是 0，用它的地方照不知道来说，
// 真正的毛病由设置里那一页去报。
func (w *Window) usual() int64 {
	l, err := w.sv.Spending.Limits()
	if err != nil {
		return 0
	}
	return l.Run
}

// typical 是最近一周做完的后台任务平均一件花多少，用来把上限换算成看得懂的话。一件都没有就是 0。
func (w *Window) typical() int64 {
	var sum, n int64
	for _, k := range slices.Concat(w.Roster.All.Peek(), w.Roster.Archived.Peek()) {
		for _, t := range w.sv.Tasks.Tasks(k.ID) {
			if t.Phase.Over() && t.Spent > 0 && w.sv.Now().Sub(t.Ended) < 7*24*time.Hour {
				sum, n = sum+t.Spent, n+1
			}
		}
	}
	if n == 0 {
		return 0
	}
	return sum / n
}
