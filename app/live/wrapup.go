package live

import (
	"slices"

	"github.com/liustack/mywhale/app/whales"
)

// WrapUp 让一头鲸鱼收工：从 Whales 里到 WrappedUp 里，例行任务都停。主鲸鱼不能收工，
// 手上还有事的也先不能，错误里说的就是给人看的话。对它说一句话，它就回到 Whales 里。
func (l *Live) WrapUp(id int64) error {
	err := l.using(func() error { return l.stays(id, l.eng.WrapUp(l.ctx, id)) })
	l.now(dirt{pod: true, routines: map[int64]bool{id: true}})
	return err
}

// WrappedUp 是收工的那些。变了和 Whales 变了是同一声通知。
func (l *Live) WrappedUp() []whales.Whale {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.wrapped)
}

// StoppedRoutines 是一头鲸鱼收工时停下的例行任务里，还有几件没问过你。它回来以后不是 0
// 就该问一句要不要接着，答案交给 SettleRoutines。变了和 Whales 变了是同一声通知。
func (l *Live) StoppedRoutines(id int64) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, w := range l.all {
		if w.ID == id {
			return w.StoppedRoutines
		}
	}
	return 0
}

// SettleRoutines 是你的回答：接着，或者就停着。答过就不用再问。
func (l *Live) SettleRoutines(id int64, goOn bool) error {
	err := l.using(func() error { return l.eng.SettleRoutines(l.ctx, id, goOn) })
	l.now(dirt{pod: true, routines: map[int64]bool{id: true}})
	return err
}
