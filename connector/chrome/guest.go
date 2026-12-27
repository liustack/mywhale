package chrome

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/coder/websocket"
)

// guest is the Playwright of a whale at the hub.
type guest struct {
	h     *hub
	whale int64
	// root is the session it has with the browser. It does not know of it: to
	// Playwright it is the browser itself.
	root string
	conn *websocket.Conn
	ctx  context.Context
	end  context.CancelFunc
	out  chan struct{} // closed when it is out for good

	mu    sync.Mutex
	queue []message
	more  chan struct{}
}

// host talks to the Playwright of a whale until either hangs up. One that is there
// already goes.
func (h *hub) host(ctx context.Context, whaleID int64, conn *websocket.Conn) error {
	g := &guest{h: h, whale: whaleID, conn: conn, more: make(chan struct{}, 1), out: make(chan struct{})}
	g.ctx, g.end = context.WithCancel(ctx)
	defer g.end()
	var got struct{ SessionID string }
	if err := h.do(g.ctx, "", "Target.attachToBrowserTarget", struct{}{}, &got); err != nil {
		return err
	}
	g.root = got.SessionID
	h.mu.Lock()
	if h.over {
		h.mu.Unlock()
		return errGone
	}
	before := h.guests[whaleID]
	h.guests[whaleID] = g
	h.sessions[g.root] = g
	h.mu.Unlock()
	if before != nil {
		before.hangUp()
	}
	defer close(g.out)
	defer g.leave()
	if h.held(whaleID) {
		return errors.New("chrome: the user has taken it this very moment")
	}
	go g.write()
	for {
		_, raw, err := conn.Read(g.ctx)
		if err != nil {
			return err
		}
		var m message
		if err := json.Unmarshal(raw, &m); err != nil {
			return err
		}
		g.asks(m)
	}
}

// hangUp ends the connection. Chrome keeps the tabs.
func (g *guest) hangUp() { g.end() }

func (g *guest) leave() {
	h := g.h
	h.mu.Lock()
	if h.guests[g.whale] == g {
		delete(h.guests, g.whale)
	}
	for s, of := range h.sessions {
		if of == g {
			delete(h.sessions, s)
		}
	}
	h.mu.Unlock()
	b, _ := json.Marshal(map[string]string{"sessionId": g.root})
	h.send(message{Method: "Target.detachFromTarget", Params: b}, func(message) {})
	g.end()
	g.conn.CloseNow()
}

// tell queues what it gets to hear. Whoever listens to Chrome must not wait for it.
func (g *guest) tell(m message) {
	g.mu.Lock()
	g.queue = append(g.queue, m)
	g.mu.Unlock()
	select {
	case g.more <- struct{}{}:
	default:
	}
}

func (g *guest) write() {
	defer g.end()
	for {
		g.mu.Lock()
		all := g.queue
		g.queue = nil
		g.mu.Unlock()
		for _, m := range all {
			b, err := json.Marshal(m)
			if err != nil || g.conn.Write(g.ctx, websocket.MessageText, b) != nil {
				return
			}
		}
		select {
		case <-g.more:
		case <-g.ctx.Done():
			return
		}
	}
}

func (g *guest) answer(to message, result any) {
	b, err := json.Marshal(result)
	if err != nil {
		g.refuse(to, err.Error())
		return
	}
	g.tell(message{ID: to.ID, SessionID: to.SessionID, Result: b})
}

func (g *guest) refuse(to message, why string) {
	m := failure(why)
	m.ID, m.SessionID = to.ID, to.SessionID
	g.tell(m)
}

// pass makes a call for it.
func (g *guest) pass(m message) {
	id, session := m.ID, m.SessionID
	if session == "" {
		m.SessionID = g.root
	}
	g.h.send(m, func(got message) {
		got.ID, got.SessionID = id, session
		g.tell(got)
	})
}

// asks is a call it makes. Of the browser as a whole it gets what it needs to work
// with its own tabs, and nothing it could use to get at those of others.
func (g *guest) asks(m message) {
	if m.Method == "Page.bringToFront" {
		g.answer(m, struct{}{}) // the window comes to the front when the user wants it
		return
	}
	if m.SessionID != "" {
		g.h.mu.Lock()
		own := g.h.sessions[m.SessionID] == g
		g.h.mu.Unlock()
		if !own || strings.HasPrefix(m.Method, "Browser.") {
			g.refuse(m, m.Method+" is not for this session")
			return
		}
		g.pass(m)
		return
	}
	switch m.Method {
	case "Browser.getVersion":
		g.pass(m)
	case "Browser.close":
		g.answer(m, struct{}{}) // it is not its own
	case "Target.setAutoAttach":
		// Chrome would attach it to every page there is.
		go func() {
			for _, id := range g.h.of(g.whale) {
				g.attach(id)
			}
			g.answer(m, struct{}{})
		}()
	case "Target.createTarget":
		go g.create(m)
	case "Target.getTargetInfo", "Target.closeTarget":
		var p targetInfo
		if m.Params != nil && json.Unmarshal(m.Params, &p) != nil || p.TargetID != "" && !g.h.owns(g.whale, p.TargetID) {
			g.refuse(m, "no such target")
			return
		}
		g.pass(m)
	default:
		g.refuse(m, m.Method+" is not for whales")
	}
}

// attach lets it in on a tab. The event that says so gets to it before this
// returns.
func (g *guest) attach(target string) error {
	return g.h.do(g.ctx, g.root, "Target.attachToTarget", map[string]any{"targetId": target, "flatten": true}, nil)
}

// create opens a tab. Playwright counts on hearing of it before the answer.
func (g *guest) create(m message) {
	var p struct{ URL string }
	if err := json.Unmarshal(m.Params, &p); err != nil {
		g.refuse(m, err.Error())
		return
	}
	var got targetInfo
	err := g.h.do(g.ctx, "", "Target.createTarget", map[string]any{"url": p.URL, "background": true}, &got)
	if err == nil {
		g.h.mu.Lock()
		g.h.tabs = append(g.h.tabs, tab{got.TargetID, g.whale})
		g.h.mu.Unlock()
		err = g.attach(got.TargetID)
	}
	if err != nil {
		g.refuse(m, err.Error())
		return
	}
	g.answer(m, map[string]string{"targetId": got.TargetID})
}
