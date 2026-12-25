package live

import "github.com/liustack/mywhale/engine"

// Hear 收下一件排着队才轮到的事，和 pump 一样。
func (l *Live) Hear(ev engine.Event) {
	l.turn.Lock()
	defer l.turn.Unlock()
	d := clean()
	l.take(ev, &d)
	l.refresh(d)
}
