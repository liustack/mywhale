package chrome

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
)

// message is one of the protocol Chrome speaks with those who move it: a call, the
// answer to one, or an event. SessionID says which page it is about, or which of
// those who listen. Nobody says anything about the browser itself without one but
// the hub.
type message struct {
	ID        int64           `json:"id,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     json.RawMessage `json:"error,omitempty"`
}

var errGone = errors.New("chrome: the browser is gone")

// hub is one run of Chrome, and the only one who talks to it. The Playwright of
// each whale talks to the hub, which lets it see the tabs of that whale and no
// others.
type hub struct {
	in    io.Writer
	pid   int
	gone  chan struct{} // closed when Chrome has ended
	left  func(whaleID int64)
	held  func(whaleID int64) bool // its tabs are with the user
	saved func(whaleID int64, path string)

	writing sync.Mutex // before mu

	mu       sync.Mutex
	last     int64
	waits    map[int64]func(message)
	tabs     []tab
	guests   map[int64]*guest    // by whale
	sessions map[string]*guest   // whose session it is
	loads    map[string]int64    // downloads, and the whale each is of
	framed   map[string][]string // sessions of the frames in one of ours, see framesIn
	over     bool
}

// tab is a page of a whale. The others in the window are the user's.
type tab struct {
	id    string
	whale int64
}

func newHub(in io.Writer) *hub {
	return &hub{in: in, gone: make(chan struct{}), left: func(int64) {}, held: func(int64) bool { return false }, saved: func(int64, string) {}, waits: map[int64]func(message){}, guests: map[int64]*guest{}, sessions: map[string]*guest{}, loads: map[string]int64{}, framed: map[string][]string{}}
}

// open has Chrome tell of its pages and downloads.
func (h *hub) open(ctx context.Context, downloads string) error {
	if err := h.do(ctx, "", "Target.setDiscoverTargets", map[string]any{"discover": true}, nil); err != nil {
		return err
	}
	how := map[string]any{"behavior": "default", "eventsEnabled": true}
	if downloads != "" {
		how["behavior"], how["downloadPath"] = "allow", downloads
	}
	return h.do(ctx, "", "Browser.setDownloadBehavior", how, nil)
}

// listen reads what Chrome says until it ends.
func (h *hub) listen(out io.Reader) {
	r := bufio.NewReaderSize(out, 1<<16)
	for {
		raw, err := r.ReadBytes(0)
		if err != nil {
			break
		}
		var m message
		if json.Unmarshal(bytes.TrimSuffix(raw, []byte{0}), &m) != nil {
			break // somebody would wait for ever for what this was
		}
		h.take(m)
	}
	h.mu.Lock()
	h.over = true
	waits, guests := h.waits, h.guests
	h.waits, h.guests = nil, nil
	whales := map[int64]bool{}
	for _, t := range h.tabs {
		whales[t.whale] = true
	}
	h.tabs = nil
	h.mu.Unlock()
	close(h.gone)
	for _, answer := range waits {
		answer(failure(errGone.Error()))
	}
	for _, g := range guests {
		g.hangUp()
	}
	for id := range whales {
		h.left(id)
	}
}

func failure(text string) message {
	b, _ := json.Marshal(map[string]any{"code": -32000, "message": text})
	return message{Error: b}
}

// send makes a call and has the answer given to answer, on the goroutine that
// listens.
func (h *hub) send(m message, answer func(message)) {
	h.mu.Lock()
	if h.over {
		h.mu.Unlock()
		answer(failure(errGone.Error()))
		return
	}
	h.last++
	m.ID = h.last
	h.waits[m.ID] = answer
	h.mu.Unlock()
	b, err := json.Marshal(m)
	if err == nil {
		h.writing.Lock()
		_, err = h.in.Write(append(b, 0))
		h.writing.Unlock()
	}
	if err == nil {
		return
	}
	h.mu.Lock()
	_, waits := h.waits[m.ID]
	delete(h.waits, m.ID)
	h.mu.Unlock()
	if waits {
		answer(failure(err.Error()))
	}
}

// do makes a call and waits for the answer. It must not be called by whoever
// listens.
func (h *hub) do(ctx context.Context, session, method string, params, into any) error {
	b, err := json.Marshal(params)
	if err != nil {
		return err
	}
	got := make(chan message, 1)
	h.send(message{SessionID: session, Method: method, Params: b}, func(m message) { got <- m })
	select {
	case m := <-got:
		if m.Error != nil {
			return fmt.Errorf("chrome: %s: %s", method, m.Error)
		}
		if into == nil {
			return nil
		}
		return json.Unmarshal(m.Result, into)
	case <-ctx.Done():
		return ctx.Err()
	}
}

type targetInfo struct{ TargetID, Type, OpenerID string }

// take passes on what Chrome says.
func (h *hub) take(m message) {
	if m.ID != 0 {
		h.mu.Lock()
		answer := h.waits[m.ID]
		delete(h.waits, m.ID)
		h.mu.Unlock()
		if answer != nil {
			answer(m)
		}
		return
	}
	if m.SessionID == "" {
		h.heard(m)
		return
	}
	var p struct{ SessionID string }
	h.mu.Lock()
	g := h.sessions[m.SessionID]
	if frames, ours := h.framed[m.SessionID]; ours && json.Unmarshal(m.Params, &p) == nil {
		switch m.Method {
		case "Target.attachedToTarget":
			h.framed[m.SessionID] = append(frames, p.SessionID)
		case "Target.detachedFromTarget":
			h.framed[m.SessionID] = slices.DeleteFunc(frames, func(f string) bool { return f == p.SessionID })
			h.forget(p.SessionID)
		}
	}
	if g != nil && json.Unmarshal(m.Params, &p) == nil {
		switch m.Method {
		case "Target.attachedToTarget":
			h.sessions[p.SessionID] = g
		case "Target.detachedFromTarget":
			delete(h.sessions, p.SessionID)
		}
	}
	h.mu.Unlock()
	if g == nil {
		return
	}
	if m.SessionID == g.root {
		m.SessionID = ""
	}
	g.tell(m)
}

// heard is what Chrome tells the hub of all pages.
func (h *hub) heard(m message) {
	switch m.Method {
	case "Target.targetCreated":
		var p struct{ TargetInfo targetInfo }
		if json.Unmarshal(m.Params, &p) != nil || p.TargetInfo.Type != "page" {
			return
		}
		h.mu.Lock()
		i := slices.IndexFunc(h.tabs, func(t tab) bool { return p.TargetInfo.OpenerID != "" && t.id == p.TargetInfo.OpenerID })
		if i < 0 {
			h.mu.Unlock()
			return
		}
		// A page of a whale has opened it.
		whale := h.tabs[i].whale
		h.tabs = append(h.tabs, tab{p.TargetInfo.TargetID, whale})
		g := h.guests[whale]
		h.mu.Unlock()
		if g != nil {
			go g.attach(p.TargetInfo.TargetID)
		}
	case "Target.targetDestroyed":
		var p targetInfo
		if json.Unmarshal(m.Params, &p) != nil {
			return
		}
		h.mu.Lock()
		i := slices.IndexFunc(h.tabs, func(t tab) bool { return t.id == p.TargetID })
		if i < 0 {
			h.mu.Unlock()
			return
		}
		whale := h.tabs[i].whale
		h.tabs = slices.Delete(h.tabs, i, i+1)
		more := slices.ContainsFunc(h.tabs, func(t tab) bool { return t.whale == whale })
		h.mu.Unlock()
		if !more {
			h.left(whale)
		}
	case "Browser.downloadWillBegin":
		var p struct{ FrameID, GUID string }
		if json.Unmarshal(m.Params, &p) != nil {
			return
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		// The outermost frame of a page has the name of the page.
		if i := slices.IndexFunc(h.tabs, func(t tab) bool { return t.id == p.FrameID }); i >= 0 {
			h.loads[p.GUID] = h.tabs[i].whale
		}
	case "Browser.downloadProgress":
		var p struct{ GUID, State, FilePath string }
		if json.Unmarshal(m.Params, &p) != nil || p.State == "inProgress" {
			return
		}
		h.mu.Lock()
		whale, ok := h.loads[p.GUID]
		delete(h.loads, p.GUID)
		h.mu.Unlock()
		if ok && p.State == "completed" && p.FilePath != "" {
			h.saved(whale, p.FilePath)
		}
	}
}

// of gives the tabs of a whale, the newest last.
func (h *hub) of(whaleID int64) (out []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, t := range h.tabs {
		if t.whale == whaleID {
			out = append(out, t.id)
		}
	}
	return out
}

func (h *hub) owns(whaleID int64, target string) bool { return slices.Contains(h.of(whaleID), target) }
