package fake

import (
	"cmp"
	"slices"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/app/whales"
)

// asides 是消息串。串里的话和主对话的放在一起，记在挂着的那条消息的负数名下，
// 发、回、停就都是同一套。
type asides struct {
	whale map[int64]int64 // 哪条消息下面有串，是哪头鲸鱼的
	seen  map[int64]int64 // 看到哪一条了
}

// side 算一串露在主对话里的样子，没人说过话就是 nil。拿着锁叫。
func (w *World) side(root int64) *chat.Side {
	s := &chat.Side{Root: root, Whale: w.asides.whale[root], Pace: w.pace(-root)}
	for _, e := range w.talks[-root] {
		if e.Kind == chat.Approval && e.Request.Verdict == approvals.Pending {
			s.Waiting = true
		}
		if e.Kind != chat.User && e.Kind != chat.Whale || e.Text == "" { // 还没写出字的不算
			continue
		}
		s.Replies++
		s.Last, s.Mine, s.At = plain(e.Text), e.Kind == chat.User, e.At
		if e.Kind == chat.Whale && !e.Writing && e.ID > w.asides.seen[root] {
			s.Unread++
		}
	}
	if s.Replies == 0 {
		return nil
	}
	if s.Pace == chat.Busy {
		s.Doing = "在回你"
	}
	return s
}

// sideChanged 让主对话里那一条跟上它下面的串。
func (w *World) sideChanged(root int64) {
	w.mu.Lock()
	whale := w.asides.whale[root]
	e := w.entry(whale, root)
	if e == nil {
		w.mu.Unlock()
		return
	}
	e.Side = w.side(root)
	ev := chat.Event{What: chat.Changed, Entry: *e}
	w.mu.Unlock()
	w.emit(whale, ev)
	w.changed()
}

// asideOf 是一头鲸鱼的串合起来的样子。拿着锁叫。
func (w *World) asideOf(whale int64) (out whales.Aside) {
	for _, s := range w.sidesOf(whale) {
		out.Unread += s.Unread
		switch {
		case s.Waiting:
			out.State = whales.Waiting
		case s.Pace == chat.Busy && out.State == "":
			out.State = whales.Working
		}
	}
	return out
}

func (w *World) sidesOf(whale int64) []chat.Side {
	var out []chat.Side
	for root, of := range w.asides.whale {
		if s := w.side(root); of == whale && s != nil {
			out = append(out, *s)
		}
	}
	slices.SortFunc(out, func(a, b chat.Side) int { return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.Root, a.Root)) })
	return out
}

func (w *World) pendingAside() []pending.Item {
	var out []pending.Item
	for root, whale := range w.asides.whale {
		for i := range w.talks[-root] {
			if e := &w.talks[-root][i]; e.Request != nil && e.Request.Verdict == approvals.Pending {
				out = append(out, pending.Item{ID: e.ID, Whale: whale, Entry: e.ID, Thread: root, At: e.At, Request: e.Request})
			}
		}
	}
	return out
}

type sides struct{ w *World }

func (s sides) Threads(whale int64) []chat.Side {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	return s.w.sidesOf(whale)
}

func (s sides) Watch(fn func()) func() { return s.w.watch(fn) }

func (s sides) Root(whale, root int64) (chat.Entry, bool) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	if e := s.w.entry(whale, root); e != nil {
		return *e, true
	}
	return chat.Entry{}, false
}

func (s sides) Entries(_, root, before int64, n int) []chat.Entry {
	return talks(s).Entries(-root, before, n)
}

func (s sides) Open(_, root int64, n int, fn func(chat.Event)) ([]chat.Entry, chat.Pace, func()) {
	return talks(s).Watch(-root, n, fn)
}

func (s sides) Send(whale, root int64, d chat.Draft) error {
	s.w.mu.Lock()
	ok := s.w.entry(whale, root) != nil
	if ok {
		s.w.asides.whale[root] = whale
	}
	s.w.mu.Unlock()
	if !ok {
		return errNotFound
	}
	return talks(s).Send(-root, d)
}

func (s sides) Stop(_, root int64) error { return talks(s).Stop(-root) }

func (s sides) Seen(_, root int64) {
	s.w.mu.Lock()
	es := s.w.talks[-root]
	fresh := len(es) > 0 && es[len(es)-1].ID > s.w.asides.seen[root]
	if fresh {
		s.w.asides.seen[root] = es[len(es)-1].ID
	}
	s.w.mu.Unlock()
	if fresh {
		s.w.sideChanged(root)
	}
}

// AskAside 让最近的那一串里冒出一张审批，演示串里在等你。返回它挂在哪条消息下面。
func (w *World) AskAside(whale int64) (root int64) {
	w.mu.Lock()
	all := w.sidesOf(whale)
	if len(all) == 0 {
		w.mu.Unlock()
		return 0
	}
	root = all[0].Root
	e := w.add(-root, chat.Entry{Kind: chat.Approval, Request: &approvals.Request{
		ID: w.id(), Whale: whale, Title: "运行一条命令", Why: "量一下另一种算法要多久", Dir: "~/项目/航海图", Commands: []string{"go test -bench Scroll ./app"}, Verdict: approvals.Pending, At: w.now(),
	}})
	w.mu.Unlock()
	w.emit(-root, chat.Event{What: chat.Added, Entry: e})
	return root
}

// seedAsides 在主鲸鱼的对话里放两串：一串聊完了有未读，一串很短，已经看过。
func (w *World) seedAsides(ago func(time.Duration) time.Time) {
	under := func(text func(chat.Entry) bool, seen bool, es ...chat.Entry) {
		i := slices.IndexFunc(w.talks[Main], text)
		if i < 0 {
			return
		}
		root := w.talks[Main][i].ID
		w.asides.whale[root] = Main
		for _, e := range es {
			last := w.add(-root, e)
			if seen || e.Kind == chat.User {
				w.asides.seen[root] = last.ID
			}
		}
		w.talks[Main][i].Side = w.side(root)
	}
	say := func(at time.Duration, text string) chat.Entry {
		return chat.Entry{Kind: chat.User, Delivery: chat.Sent, At: ago(at), Text: text}
	}
	answer := func(at time.Duration, text string) chat.Entry {
		return chat.Entry{Kind: chat.Whale, At: ago(at), Text: text}
	}
	under(func(e chat.Entry) bool {
		return e.Kind == chat.Whale && len(e.Text) > 400 && e.At.After(ago(3*time.Hour))
	}, false,
		say(80*time.Minute, "最慢那一帧 6.4 毫秒是在什么机器上量的？"),
		answer(79*time.Minute, "一台 M2 Air，接着电源，窗口开到最大。换成电池供电会慢一点，最慢 **7.1 毫秒**。"),
		say(78*time.Minute, "那「不到 7 毫秒」就不严谨了。"),
		chat.Entry{Kind: chat.Tool, At: ago(77 * time.Minute), Activity: &chat.Activity{Steps: []chat.Step{{Do: chat.DeedRead, Object: "测试报告.pdf", Took: 900 * time.Millisecond, Output: "第 4 页"}}}},
		answer(76*time.Minute, "对。报告第 4 页写明是接电源量的，我建议改成「接着电源时每帧不到 7 毫秒」。"))
	under(func(e chat.Entry) bool { return e.Kind == chat.User && e.At.After(ago(93*time.Minute)) }, true,
		say(90*time.Minute, "要楼里就有洗衣机的，别让我抱着衣服出门。"),
		answer(89*time.Minute, "明白，我转告那边。"))
}
