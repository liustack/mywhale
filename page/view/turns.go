package view

import (
	"context"
	"slices"
	"sync"
)

// turns lets one page run at a time, whoever wants to see it. The user goes
// first: a look that has its turn then gives way, and asks for another.
type turns struct {
	mu    sync.Mutex
	taken bool
	way   context.CancelFunc // has the one whose turn it is give way, nil for the user
	users []*waiting
	looks []*waiting
}

type waiting struct {
	way   context.CancelFunc
	given chan struct{}
}

// take waits for a turn, which give ends. way is nil for the user. It is false
// when ctx ended first, and then there is no turn to give back.
func (t *turns) take(ctx context.Context, way context.CancelFunc) bool {
	t.mu.Lock()
	if !t.taken {
		t.taken, t.way = true, way
		t.mu.Unlock()
		return true
	}
	w := &waiting{way, make(chan struct{})}
	line := &t.looks
	if way == nil {
		line = &t.users
		if t.way != nil {
			t.way()
		}
	}
	*line = append(*line, w)
	t.mu.Unlock()
	select {
	case <-w.given:
		return true
	case <-ctx.Done():
	}
	t.mu.Lock()
	i := slices.Index(*line, w)
	if i >= 0 {
		*line = slices.Delete(*line, i, i+1)
	}
	t.mu.Unlock()
	if i < 0 { // it came just now
		t.give()
	}
	return false
}

func (t *turns) give() {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, line := range []*[]*waiting{&t.users, &t.looks} {
		if len(*line) > 0 {
			w := (*line)[0]
			*line = (*line)[1:]
			t.way = w.way
			close(w.given)
			return
		}
	}
	t.taken, t.way = false, nil
}
