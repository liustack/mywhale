package chrome

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/liustack/mywhale/connector"
)

// glimpse is a picture of a page being taken.
type glimpse struct {
	whale int64
	end   context.CancelFunc
	over  chan struct{} // closed when it is
}

var errHeld = errors.New("chrome: the user has this page")

// Glimpse has Chrome draw the page, and does not look at the screen, so the window may
// be covered, minimized or on another desktop. Playwright is not in it: the whale
// would have to wait for it, and it moves the page for a picture.
func (b *Browser) Glimpse(ctx context.Context, whaleID int64, address string, may func(connector.Reading) bool) ([]byte, error) {
	ctx, end := context.WithCancel(ctx)
	defer end()
	g := &glimpse{whale: whaleID, end: end, over: make(chan struct{})}
	b.mu.Lock()
	h, held := b.hub, b.held[whaleID]
	if h == nil || held {
		b.mu.Unlock()
		if held {
			return nil, errHeld
		}
		return nil, errGone
	}
	b.shots[g] = true
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.shots, g)
		b.mu.Unlock()
		close(g.over)
	}()
	target, err := h.tabAt(ctx, whaleID, address)
	if err != nil {
		return nil, err
	}
	shot, err := h.glimpse(ctx, target, may)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return shot, err
}

// tabAt gives the newest tab of a whale at an address, or its newest one.
func (h *hub) tabAt(ctx context.Context, whaleID int64, address string) (string, error) {
	tabs := h.of(whaleID)
	if len(tabs) == 0 {
		return "", errNoTab
	}
	for _, id := range slices.Backward(tabs) {
		var got struct{ TargetInfo struct{ URL string } }
		if err := h.do(ctx, "", "Target.getTargetInfo", map[string]any{"targetId": id}, &got); err != nil {
			return "", err
		}
		if got.TargetInfo.URL == address {
			return id, nil
		}
	}
	return tabs[len(tabs)-1], nil
}

// glimpse works over a session of its own, which is gone afterwards.
func (h *hub) glimpse(ctx context.Context, target string, may func(connector.Reading) bool) ([]byte, error) {
	session, err := h.visit(ctx, target)
	if err != nil {
		return nil, err
	}
	defer h.quit(session)
	ok := func() (bool, error) {
		now, err := h.read(ctx, session)
		return err == nil && may(now), err
	}
	if yes, err := ok(); !yes {
		return nil, err
	}
	// As it is: with a cut-out or in another size Chrome would lay the page out anew,
	// and the user might see it jump.
	var shot struct{ Data []byte }
	if err := h.do(ctx, session, "Page.captureScreenshot", map[string]any{"format": "jpeg", "quality": 60}, &shot); err != nil {
		return nil, err
	}
	if yes, err := ok(); !yes { // the page went on meanwhile
		return nil, err
	}
	return shot.Data, nil
}

// visit connects to a tab. Should ctx end first, it quits by itself once it is in.
func (h *hub) visit(ctx context.Context, target string) (session string, err error) {
	params, err := json.Marshal(map[string]any{"targetId": target, "flatten": true})
	if err != nil {
		return "", err
	}
	in, left := make(chan message), make(chan struct{})
	h.send(message{Method: "Target.attachToTarget", Params: params}, func(m message) {
		go func() { // whoever listens to Chrome must not wait
			select {
			case in <- m:
			case <-left:
				if id, err := attached(m); err == nil {
					h.quit(id)
				}
			}
		}()
	})
	select {
	case m := <-in:
		return attached(m)
	case <-ctx.Done():
		close(left)
		return "", ctx.Err()
	}
}

func attached(m message) (session string, err error) {
	if m.Error != nil {
		return "", fmt.Errorf("chrome: Target.attachToTarget: %s", m.Error)
	}
	var got struct{ SessionID string }
	err = json.Unmarshal(m.Result, &got)
	return got.SessionID, err
}

// quit ends a session, and those of the frames in it.
func (h *hub) quit(session string) {
	h.mu.Lock()
	h.forget(session)
	h.mu.Unlock()
	b, _ := json.Marshal(map[string]string{"sessionId": session})
	h.send(message{Method: "Target.detachFromTarget", Params: b}, func(message) {})
}

// read finds the fields of a page and of all frames in it. No script runs for that,
// so the page can neither notice nor lie. A frame of another site has a process and a
// session of its own.
func (h *hub) read(ctx context.Context, session string) (now connector.Reading, err error) {
	todo := []string{session}
	for i := 0; i < len(todo); i++ {
		frames, err := h.framesIn(ctx, todo[i])
		if err != nil {
			return now, err
		}
		todo = append(todo, frames...)
		var s snapshot
		if err := h.do(ctx, todo[i], "DOMSnapshot.captureSnapshot", map[string]any{"computedStyles": []string{"visibility"}}, &s); err != nil {
			return now, err
		}
		if len(s.Documents) == 0 {
			return now, errors.New("chrome: a frame has nothing in it")
		}
		if i == 0 {
			now.URL = s.text(s.Documents[0].DocumentURL)
		}
		now.Fields = append(now.Fields, s.fields()...)
	}
	return now, nil
}

// framesIn gives a session for each frame right below that has a process of its own.
func (h *hub) framesIn(ctx context.Context, session string) (frames []string, err error) {
	h.mu.Lock()
	if _, ok := h.framed[session]; !ok {
		h.framed[session] = nil
	}
	h.mu.Unlock()
	// Chrome tells of those there are before it answers, and of others as they come.
	err = h.do(ctx, session, "Target.setAutoAttach", map[string]any{
		"autoAttach": true, "waitForDebuggerOnStart": false, "flatten": true, "filter": []any{map[string]string{"type": "iframe"}},
	}, nil)
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.framed[session]), err
}

// forget is for a session that is gone, with those of the frames in it. mu is held.
func (h *hub) forget(session string) {
	frames := h.framed[session]
	delete(h.framed, session)
	for _, f := range frames {
		h.forget(f)
	}
}

// snapshot is as much as is needed of what Chrome says of a page. It has what the user
// typed as well, which is not taken over from there.
type snapshot struct {
	Strings   []string
	Documents []struct {
		DocumentURL int
		Nodes       struct {
			NodeName   []int
			Attributes [][]int // names and values in turn
		}
		Layout struct {
			NodeIndex []int
			Bounds    [][]float64 // x, y, width, height
			Styles    [][]int
		}
	}
}

func (s *snapshot) text(i int) string {
	if i < 0 || i >= len(s.Strings) {
		return ""
	}
	return s.Strings[i]
}

func (s *snapshot) fields() (out []connector.Field) {
	for _, d := range s.Documents {
		shown := map[int]bool{}
		for i, node := range d.Layout.NodeIndex {
			if i < len(d.Layout.Bounds) && i < len(d.Layout.Styles) {
				at, style := d.Layout.Bounds[i], d.Layout.Styles[i]
				shown[node] = len(at) == 4 && at[2] > 0 && at[3] > 0 && len(style) == 1 && s.text(style[0]) == "visible"
			}
		}
		for node, name := range d.Nodes.NodeName {
			if !strings.EqualFold(s.text(name), "input") {
				continue
			}
			f := connector.Field{Attrs: map[string]string{}, Shown: shown[node]}
			if node < len(d.Nodes.Attributes) {
				for pair := range slices.Chunk(d.Nodes.Attributes[node], 2) {
					if len(pair) == 2 {
						f.Attrs[strings.ToLower(s.text(pair[0]))] = s.text(pair[1])
					}
				}
			}
			out = append(out, f)
		}
	}
	return out
}
