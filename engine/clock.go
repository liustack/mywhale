package engine

import (
	"context"
	"time"
)

// Clock is where the engine gets the time and its timers from.
type Clock interface {
	Now() time.Time
	// AfterFunc calls f in its own goroutine once d has passed. stop keeps it
	// from being called, if it has not been.
	AfterFunc(d time.Duration, f func()) (stop func())
}

// RealClock is the clock of the machine.
type RealClock struct{}

func (RealClock) Now() time.Time { return time.Now() }

func (RealClock) AfterFunc(d time.Duration, f func()) (stop func()) {
	t := time.AfterFunc(d, f)
	return func() { t.Stop() }
}

// timeout is context.WithTimeout on the engine's clock. It also ends with the
// engine.
func (e *Engine) timeout(d time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(e.ctx)
	stop := e.cfg.Clock.AfterFunc(d, func() { cancel(context.DeadlineExceeded) })
	return ctx, func() {
		stop()
		cancel(context.Canceled)
	}
}
