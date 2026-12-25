package live

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/avatar"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

type pod struct{ l *Live }

func (p pod) Whales() []whales.Whale {
	p.l.mu.Lock()
	defer p.l.mu.Unlock()
	return slices.Clone(p.l.pod)
}

func (p pod) Watch(fn func()) (stop func()) { return p.l.podW.watch(fn) }

// readPod 重读鲸鱼列表。
func (l *Live) readPod() error {
	all, err := l.eng.Whales(l.ctx, true)
	if err != nil {
		return reading(locales.ReadWhales, err)
	}
	names := make(map[int64]string, len(all))
	for _, w := range all {
		names[w.ID] = w.Name
	}
	var out, wrapped []whales.Whale
	for _, w := range all {
		v := whales.Whale{
			ID: w.ID, Name: w.Name, Look: whales.Look{Seed: w.Look.Seed, Sea: avatar.Sea(w.Look.Sea)}, Duty: w.Duty, Main: w.Primary, Pinned: w.Pinned,
			State: whales.State(w.Status.State), Doing: doing(w.ID, w.Status, names),
			Aside: whales.Aside{Unread: w.UnreadInThreads, State: whales.State(w.Status.Threads)},
			Last:  l.newest(w.LastText, w.Last), LastAt: w.LastAt, Unread: w.Unread, Waiting: w.Waiting,
		}
		if w.Hidden {
			wrapped = append(wrapped, v)
		} else {
			out = append(out, v)
		}
	}
	// 主鲸鱼总在最上面，其余照引擎给的顺序，置顶的已经在前。
	slices.SortStableFunc(out, func(a, b whales.Whale) int { return -cmp.Compare(rank(a), rank(b)) })
	l.mu.Lock()
	asked := slices.EqualFunc(l.all, all, func(a, b engine.Whale) bool { return a.ID == b.ID && a.StoppedRoutines == b.StoppedRoutines })
	l.all = all
	l.mu.Unlock()
	changed := swap(&l.mu, &l.pod, out)
	if swap(&l.mu, &l.wrapped, wrapped) || changed || !asked {
		l.podW.tell()
	}
	return nil
}

// doing 是一头鲸鱼在一条对话里此刻在做什么。
func doing(whaleID int64, s engine.Status, names map[int64]string) string {
	if s.Stopping {
		return locales.TaskStopping()
	}
	if why := waiting(whaleID, s.Wait, names); why != "" {
		return why
	}
	return cmp.Or(retrying(s.Retry), deed(s.Doing), kit.List(s.Jobs...))
}

// newest 是列表里最新的那一行。是谁说的话就用原话，不是的由这里写成句子。
func (l *Live) newest(said string, m *engine.Message) string {
	if m == nil {
		return bare(said)
	}
	return bare(l.lastLine(*m))
}

// waiting 说你的话还没送到它那里，是在等什么。没在等就空着。
func waiting(whale int64, w engine.Wait, names map[int64]string) string {
	switch w.For {
	case engine.WaitOthers:
		var others []string
		for _, id := range w.Whales {
			if name := names[id]; id != whale && name != "" {
				others = append(others, name)
			}
		}
		if len(others) == 0 {
			return locales.WaitOwn()
		}
		return locales.WaitOthers(kit.List(others...))
	case engine.WaitJoining:
		return locales.OneThingWaitJoining()
	case engine.WaitDsh:
		return locales.WaitHarness()
	case engine.WaitTidying:
		return locales.WaitCleanup()
	case engine.WaitUpdate:
		return locales.WaitReopen()
	}
	return ""
}

func rank(w whales.Whale) int {
	if w.Main {
		return 1
	}
	return 0
}

func (p pod) Create(name, duty string, look whales.Look) (whales.Whale, error) {
	done, err := p.l.work.begin()
	if err != nil {
		return whales.Whale{}, err
	}
	defer done()
	n := engine.NewWhale{Name: name, Duty: duty}
	if look != (whales.Look{}) { // 没给就由引擎定
		n.Look = engine.Look{Version: int(avatar.V2), Seed: look.Seed, Sea: string(look.Sea)}
	}
	made, err := p.l.eng.CreateWhale(p.l.ctx, n)
	if err != nil && made.ID == 0 {
		return whales.Whale{}, plain(err)
	}
	if err != nil {
		p.l.faults.tell(plain(err)) // 鲸鱼有了，只是 dsh 那边没换上新配置
	}
	p.l.now(dirt{pod: true})
	for _, w := range p.Whales() {
		if w.ID == made.ID {
			return w, nil
		}
	}
	return whales.Whale{}, &saying{locales.ErrorCreatedUnread}
}

func (p pod) update(id int64, u engine.WhaleUpdate) error {
	err := p.l.using(func() error { return p.l.eng.UpdateWhale(p.l.ctx, id, u) })
	p.l.now(dirt{pod: true})
	return err
}

func (p pod) Rename(id int64, name string) error {
	return p.update(id, engine.WhaleUpdate{Name: &name})
}

func (p pod) SetDuty(id int64, duty string) error {
	duty = strings.TrimSpace(duty)
	return p.update(id, engine.WhaleUpdate{Duty: &duty})
}

func (p pod) SetPinned(id int64, on bool) error { return p.update(id, engine.WhaleUpdate{Pinned: &on}) }

// Reorder 照 ids 排。引擎要全部鲸鱼，界面没列出来的藏着的那些排在最后，次序不动。
func (p pod) Reorder(ids []int64) error {
	all, err := p.l.eng.Whales(p.l.ctx, true)
	if err != nil {
		return plain(err)
	}
	ids = slices.Clone(ids)
	for _, w := range all {
		if w.Hidden && !slices.Contains(ids, w.ID) {
			ids = append(ids, w.ID)
		}
	}
	err = p.l.using(func() error { return p.l.eng.ReorderWhales(p.l.ctx, ids) })
	p.l.now(dirt{pod: true})
	return err
}

// Facing 直接告诉引擎，它的事就不弹通知。
func (p pod) Facing(id int64) { p.l.eng.SetFocus(id) }

func (p pod) Seen(id int64) { p.seen(id, false) }

// seen 记下看过了。窗口比引擎先起来，那时的先攒着，late 是起来以后补的那一次。
func (p pod) seen(id int64, late bool) {
	l := p.l
	ms, err := l.eng.Messages(l.ctx, id, 0, 1)
	if err == nil && len(ms) > 0 {
		err = l.using(func() error { return l.eng.MarkRead(l.ctx, id, ms[0].ID) })
	}
	switch {
	case err == nil:
		l.now(dirt{pod: true})
	case errors.Is(err, engine.ErrClosed) && !late:
		l.mu.Lock()
		l.unseen[id] = true
		l.mu.Unlock()
		if l.work.started() { // 就在这一会儿起来了
			l.seenEarly()
		}
	default:
		l.faults.tell(plain(err))
	}
}

func (p pod) Delete(id int64) error {
	done, err := p.l.work.begin()
	if err != nil {
		return err
	}
	defer done()
	err = p.l.eng.DeleteWhale(p.l.ctx, id)
	p.l.now(dirt{pod: true, tray: true, folders: true})
	return plain(err)
}
