package fake

import (
	"image"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/browse"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/whales"
)

type browsers struct{ w *World }

func (b browsers) Of(whale int64) browse.State {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	return b.w.browsing[whale]
}

func (b browsers) hold(whale int64, held bool) error {
	b.w.mu.Lock()
	at := b.w.browsing[whale]
	if at.Site != "" {
		at.Held = held
		b.w.browsing[whale] = at
	}
	b.w.mu.Unlock()
	if at.Site == "" {
		return errNotFound
	}
	b.w.changed()
	return nil
}

// Show 在假数据里没有窗口可看，只记一次。
func (b browsers) Show(whale int64) error {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	if b.w.browsing[whale].Site == "" {
		return errNotFound
	}
	b.w.surf.shown++
	return nil
}

func (b browsers) View(whale int64) (image.Image, error) {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	b.w.surf.views++
	return b.w.surf.pages[whale], nil
}

// surf 是网页的画面，和看过几次。
type surf struct {
	pages        map[int64]image.Image
	views, shown int
}

// Surf 演示一头鲸鱼在用浏览器。page 是那张网页的样子，看不得的是 nil。
func (w *World) Surf(whale int64, at browse.State, page image.Image) {
	w.mu.Lock()
	if w.browsing == nil {
		w.browsing = map[int64]browse.State{}
	}
	if w.surf.pages == nil {
		w.surf.pages = map[int64]image.Image{}
	}
	w.browsing[whale], w.surf.pages[whale] = at, page
	w.mu.Unlock()
	w.changed()
}

// Views 是网页的画面拍了几次，Shown 是浏览器窗口到前面来了几次。
func (w *World) Views() int { w.mu.Lock(); defer w.mu.Unlock(); return w.surf.views }

func (w *World) Shown() int { w.mu.Lock(); defer w.mu.Unlock(); return w.surf.shown }

func (b browsers) Take(whale int64) error     { return b.hold(whale, true) }
func (b browsers) GiveBack(whale int64) error { return b.hold(whale, false) }

func (b browsers) Watch(fn func()) (stop func()) { return b.w.watch(fn) }

func (d desk) TakeBrowser(whale int64) error { return browsers(d).Take(whale) }

// Browse 让一头鲸鱼的浏览器开在一个网站上，空着是关了。
func (w *World) Browse(whale int64, site string) {
	w.Surf(whale, browse.State{Site: site}, nil)
}

// Yours 演示鲸鱼在浏览器里碰到要你自己做的一步。
func (w *World) Yours(whale int64, title string, y approvals.Yours) int64 {
	return w.Asks(whale, approvals.Request{Title: title, Yours: &y})
}

// Wonders 演示鲸鱼在对话里让你选一个。
func (w *World) Wonders(whale int64, q approvals.Question) {
	w.mu.Lock()
	q.ID, q.Whale, q.At = w.id(), whale, w.now()
	card := w.add(whale, chat.Entry{Kind: chat.Question, Question: &q})
	k := w.whale(whale)
	k.State, k.Waiting = whales.Waiting, k.Waiting+1
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Added, Entry: card})
	w.changed()
}

// Asks 演示鲸鱼在对话里拿一件事来问你。
func (w *World) Asks(whale int64, r approvals.Request) int64 {
	w.mu.Lock()
	k := w.whale(whale)
	r.ID, r.Whale, r.Verdict, r.At = w.id(), whale, approvals.Pending, w.now()
	card := w.add(whale, chat.Entry{Kind: chat.Approval, Request: &r})
	k.State, k.Waiting = whales.Waiting, k.Waiting+1
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Added, Entry: card})
	w.changed()
	return r.ID
}
