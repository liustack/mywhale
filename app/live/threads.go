package live

import (
	"errors"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/whale"
)

// 消息串。一串也是一条 talk，只是话从那条消息下面读。

type sides struct{ l *Live }

func (s sides) Threads(whaleID int64) []chat.Side { return s.l.sides.of(whaleID) }
func (s sides) Watch(fn func()) (stop func())     { return s.l.sides.watch(fn) }

// side 是一串在主对话里露出来的那一点。
func (l *Live) side(t engine.Thread) *chat.Side {
	return &chat.Side{
		Root: t.RootID, Whale: t.WhaleID, Replies: t.Replies, Unread: t.Unread, Last: bare(t.LastText), Mine: t.LastKind == whale.KindUser, At: t.LastAt,
		Pace: paceOf(t.Status), Waiting: t.Status.State == engine.Waiting, Doing: doing(t.WhaleID, t.Status, l.names()),
	}
}

func (l *Live) names() map[int64]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make(map[int64]string, len(l.all))
	for _, w := range l.all {
		out[w.ID] = w.Name
	}
	return out
}

func (l *Live) readSides(whaleID int64) ([]chat.Side, error) {
	all, err := l.eng.Threads(l.ctx, whaleID)
	if err != nil {
		return nil, gone(err)
	}
	var out []chat.Side
	for _, t := range all {
		if t.Replies > 0 {
			out = append(out, *l.side(t))
		}
	}
	return out, nil
}

// gone 放过一种错：鲸鱼刚被删掉，它的那几份列表就是空的。
func gone(err error) error {
	if errors.Is(err, whale.ErrWhaleNotFound) {
		return nil
	}
	return err
}

// sideChanged 收下一串的新样子：主对话里那一条要跟着变，串自己要知道它忙不忙。拿着 turn 叫。
func (l *Live) sideChanged(t engine.Thread) {
	if main := l.talks[t.WhaleID]; main != nil {
		main.under[t.RootID] = t
		main.change()
	}
	if own := l.asides[t.RootID]; own != nil {
		own.under[t.RootID] = t
		own.paced()
	}
}

// readUnder 读这条对话里哪几条下面有串，串只读自己。
func (t *talk) readUnder() error {
	var all []engine.Thread
	var err error
	if t.root == 0 {
		all, err = t.l.eng.Threads(t.l.ctx, t.whale)
	} else {
		all = make([]engine.Thread, 1)
		all[0], err = t.l.eng.Thread(t.l.ctx, t.root)
	}
	if err = gone(err); err != nil {
		return reading("消息串", err)
	}
	t.under = make(map[int64]engine.Thread, len(all))
	for _, s := range all {
		t.under[s.RootID] = s
	}
	return nil
}

func (l *Live) newAside(whaleID, root int64) *talk {
	t := &talk{l: l, whale: whaleID, root: root, files: map[int64][]chat.Attachment{}, fns: map[int]func(chat.Event){}}
	l.check("threads", t.readUnder())
	t.pace = paceOf(t.under[root].Status)
	return t
}

func (s sides) Root(whaleID, root int64) (chat.Entry, bool) {
	l := s.l
	l.turn.Lock()
	defer l.turn.Unlock()
	m, err := l.eng.Message(l.ctx, root)
	if errors.Is(err, whale.ErrMessageNotFound) {
		return chat.Entry{}, false
	}
	l.check("message", reading("对话", err))
	if err != nil || m.WhaleID != whaleID || m.ThreadID != 0 {
		return chat.Entry{}, false
	}
	t := l.newTalk(whaleID)
	t.msgs = []engine.Message{m}
	es := t.project()
	if len(es) == 0 {
		return chat.Entry{}, false
	}
	return es[0], true
}

func (s sides) Entries(whaleID, root, before int64, n int) []chat.Entry {
	l := s.l
	l.turn.Lock()
	defer l.turn.Unlock()
	t := l.asides[root]
	if t == nil {
		t = l.newAside(whaleID, root) // 没人在看，读完就扔
	}
	page, err := t.page(before, n)
	l.check("talk", err)
	return page
}

func (s sides) Open(whaleID, root int64, n int, fn func(chat.Event)) ([]chat.Entry, chat.Pace, func()) {
	l := s.l
	l.turn.Lock()
	defer l.turn.Unlock()
	t := l.asides[root]
	if t == nil {
		t = l.newAside(whaleID, root)
	}
	now, err := t.page(0, n)
	l.check("talk", err)
	l.asides[root] = t
	t.next++
	id := t.next
	t.fns[id] = fn
	return now, t.pace, func() {
		l.turn.Lock()
		defer l.turn.Unlock()
		delete(t.fns, id)
		if len(t.fns) == 0 && l.asides[root] == t {
			delete(l.asides, root)
		}
	}
}

func (s sides) Send(whaleID, root int64, d chat.Draft) error {
	return s.l.send(whaleID, root, d, func(o engine.Outgoing) error {
		_, err := s.l.eng.SendInThread(s.l.ctx, root, o)
		return err
	})
}

func (s sides) Stop(_, root int64) error {
	return s.l.using(func() error { return s.l.eng.StopThread(s.l.ctx, root) })
}

// Seen 记下看过了。引擎还没起来时记不下，未读还亮着，再看一眼就好。
func (s sides) Seen(_, root int64) {
	l := s.l
	ms, err := l.eng.ThreadMessages(l.ctx, root, 0, 1)
	if err == nil && len(ms) > 0 {
		err = l.using(func() error { return l.eng.MarkThreadRead(l.ctx, root, ms[0].ID) })
	}
	if err != nil && !errors.Is(err, engine.ErrClosed) {
		l.faults.tell(plain(err))
	}
}
