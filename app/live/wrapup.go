package live

import (
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

// Archive 收起一头鲸鱼，它的例行任务都停。主鲸鱼不能，手上还有事的也先不能，错误里说的就是给人看的话。
// 对它说一句话，它就回来。
func (p pod) Archive(id int64, done bool) error {
	err := p.l.using(func() error { return p.l.stays(id, heldBack(p.l.eng.WrapUp(p.l.ctx, id, done))) })
	p.settled(id)
	return err
}

// StopAndArchive 先停掉它手上的再收起来。要等停下来，最多几十秒，不在界面的协程上叫。
func (p pod) StopAndArchive(id int64, done bool) error {
	err := p.l.using(func() error { return p.l.stays(id, heldBack(p.l.eng.StopAndWrapUp(p.l.ctx, id, done))) })
	p.settled(id)
	return err
}

// heldBack 把手上还有事说成是什么事，和能不能先停掉。
func heldBack(err error) error {
	why := engine.HeldBy(err)
	if why == "" {
		return err
	}
	return &whales.HeldBack{Why: say(heldBy, why, locales.ProblemUnknown), Stoppable: why != engine.BusyHandoff}
}

// Unreach 撤销归档时记下的做成了。
func (p pod) Unreach(id int64) error {
	err := p.l.using(func() error { return p.l.eng.Unreach(p.l.ctx, id) })
	p.settled(id)
	return err
}

// Unarchive 把它放回来，没有别的事要它做。
func (p pod) Unarchive(id int64) error {
	err := p.l.using(func() error { return p.l.eng.ComeBack(p.l.ctx, id) })
	p.settled(id)
	return err
}

// Settle 是收起它时停下的例行任务接不接着。答过就不用再问。
func (p pod) Settle(id int64, goOn bool) error {
	err := p.l.using(func() error { return p.l.eng.SettleRoutines(p.l.ctx, id, goOn) })
	p.settled(id)
	return err
}

func (p pod) settled(id int64) { p.l.now(dirt{pod: true, routines: map[int64]bool{id: true}}) }
