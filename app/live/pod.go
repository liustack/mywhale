package live

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/avatar"
	"github.com/liustack/mywhale/engine"
)

type pod struct{ l *Live }

func (p pod) Whales() []whales.Whale {
	p.l.mu.Lock()
	defer p.l.mu.Unlock()
	return slices.Clone(p.l.pod)
}

func (p pod) Watch(fn func()) (stop func()) { return p.l.podW.watch(fn) }

// looks 是长相在引擎里的存法。引擎只给了形状和颜色两格文字，形状那格放长相从哪个
// 名字来，前面写上是第几版画法，颜色那格放底色。
const looks = "v2:"

func avatarOf(l whales.Look) engine.Avatar {
	return engine.Avatar{Shape: looks + l.Seed, Color: string(l.Sea)}
}

func lookOf(a engine.Avatar) (l whales.Look, ok bool) {
	seed, ok := strings.CutPrefix(a.Shape, looks)
	sea := avatar.Sea(a.Color)
	return whales.Look{Seed: seed, Sea: sea}, ok && seed != "" && slices.Contains(avatar.AllSeas(), sea)
}

// readPod 重读鲸鱼列表。还没定过长相的当场定下并存好，以后改名也不变脸。
func (l *Live) readPod() error {
	all, err := l.eng.Whales(l.ctx, false)
	if err != nil {
		return reading("鲸鱼列表", err)
	}
	var taken []whales.Look
	for _, w := range all {
		if look, ok := lookOf(w.Avatar); ok {
			taken = append(taken, look)
		}
	}
	out := make([]whales.Whale, len(all))
	for i, w := range all {
		look, ok := lookOf(w.Avatar)
		if !ok {
			look = whales.NewLook(w.Name, taken)
			taken = append(taken, look)
			a := avatarOf(look)
			if err := l.eng.UpdateWhale(l.ctx, w.ID, engine.WhaleUpdate{Avatar: &a}); err != nil {
				l.faults.tell(plain(err))
			}
		}
		out[i] = whales.Whale{
			ID: w.ID, Name: w.Name, Look: look, Duty: w.Duty, Main: w.Primary, Pinned: w.Pinned,
			State: whales.State(w.Status.State), Doing: deed(w.Status.Doing),
			Last: bare(w.LastText), LastAt: w.LastAt, Unread: w.Unread, Waiting: w.Waiting,
		}
		if w.Status.Stopping {
			out[i].Doing = "正在停"
		}
	}
	// 主鲸鱼总在最上面，其余照引擎给的顺序，置顶的已经在前。
	slices.SortStableFunc(out, func(a, b whales.Whale) int { return -cmp.Compare(rank(a), rank(b)) })
	l.mu.Lock()
	l.all = all
	l.mu.Unlock()
	if swap(&l.mu, &l.pod, out) {
		l.podW.tell()
	}
	return nil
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
	made, err := p.l.eng.CreateWhale(p.l.ctx, engine.NewWhale{Name: name, Duty: duty, Avatar: avatarOf(look)})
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
	return whales.Whale{}, errors.New("建好了，但是没读出来")
}

func (p pod) update(id int64, u engine.WhaleUpdate) error {
	err := p.l.using(func() error { return p.l.eng.UpdateWhale(p.l.ctx, id, u) })
	p.l.now(dirt{pod: true})
	return err
}

func (p pod) Rename(id int64, name string) error {
	return p.update(id, engine.WhaleUpdate{Name: &name})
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
	p.l.now(dirt{pod: true, tray: true})
	return plain(err)
}
