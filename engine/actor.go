package engine

import (
	"context"
	"errors"
	"sync"
)

// ErrClosed is returned until Start is done, and once the engine or the whale
// is gone.
var ErrClosed = errors.New("engine: not running")

// actor runs functions one at a time on its own goroutine. The queue has no
// bound, so that whoever posts, above all the reader of dsh, never waits.
type actor struct {
	mu     sync.Mutex
	queue  []func()
	closed bool
	wake   chan struct{}
	done   chan struct{}
}

func newActor() *actor {
	return &actor{wake: make(chan struct{}, 1), done: make(chan struct{})}
}

// post queues f. It reports false when the actor is closed and f will not run.
func (a *actor) post(f func()) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return false
	}
	a.queue = append(a.queue, f)
	select {
	case a.wake <- struct{}{}:
	default:
	}
	return true
}

// call runs f on the actor and waits for it. When ctx ends first, f still runs.
func (a *actor) call(ctx context.Context, f func() error) error {
	res := make(chan error, 1)
	if !a.post(func() { res <- f() }) {
		return ErrClosed
	}
	select {
	case err := <-res:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-a.done:
		select {
		case err := <-res:
			return err
		default:
			return ErrClosed
		}
	}
}

func (a *actor) run() {
	defer close(a.done)
	for range a.wake {
		for {
			a.mu.Lock()
			if len(a.queue) == 0 {
				closed := a.closed
				a.mu.Unlock()
				if closed {
					return
				}
				break
			}
			f := a.queue[0]
			a.queue = a.queue[1:]
			a.mu.Unlock()
			f()
		}
	}
}

// close lets what is queued run, takes nothing more, and does not wait.
func (a *actor) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

// abandon drops what is queued as well. Called from the actor itself, nothing
// runs after the current function.
func (a *actor) abandon() {
	a.mu.Lock()
	a.queue = nil
	a.mu.Unlock()
	a.close()
}

// lock is a mutex that may be held while the database is read or written. The
// database may sleep when it is busy, and the clock of enginetest stands still
// for whoever waits for a sync.Mutex.
type lock chan struct{}

func newLock() lock { return make(lock, 1) }

func (l lock) Lock()   { l <- struct{}{} }
func (l lock) Unlock() { <-l }
